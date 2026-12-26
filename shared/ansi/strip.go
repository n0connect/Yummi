// Package ansi removes terminal escape sequences from text that a target can write.
package ansi

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// ansiEscape matches ANSI / ECMA-48 escape sequences emitted by interactive CLI
// tools (nmap, gobuster, colored shells). Covered forms:
//   - CSI: ESC [ <params> <intermediates> <final>   (colors, cursor moves)
//   - OSC: ESC ] ... (BEL | ST)                      (window-title sets)
//   - DCS/SOS/PM/APC string sequences: ESC P/X/^/_ ... ST
//   - nF / Fp-Fs single- and multi-byte escapes
//   - 8-bit C1 forms (0x9B CSI, 0x9D OSC) and lone C1 control bytes (0x80–0x9F)
//
// (?s) lets the string-terminated forms (OSC/DCS) span newlines. The pattern is
// built from explicit byte ranges so it stays auditable.
// High codepoints (0x9B, 0x9D, the C1 range) are written as regex \x{..} rune
// escapes, not literal bytes: a literal 0x9B byte in the pattern string is
// invalid UTF-8 and regexp rejects it. The 7-bit ESC (\x1b) and BEL (\x07) are
// valid single bytes and stay literal. The 7-bit ESC forms cover virtually all
// real CLI output; the 8-bit C1 forms are kept for completeness.
var ansiEscape = regexp.MustCompile("(?s)" +
	"\x1b(?:" +
	"\\[[\x30-\x3f]*[\x20-\x2f]*[\x40-\x7e]" + // CSI
	"|\\][^\x07\x1b]*(?:\x07|\x1b\\\\)" + // OSC (BEL or ST terminator)
	"|[PX^_].*?\x1b\\\\" + // DCS/SOS/PM/APC string ... ST
	"|[\x20-\x2f]+[\x30-\x7e]" + // nF multi-byte escape
	"|[\x30-\x7e]" + // Fp/Fe/Fs single-byte escape
	")" +
	"|\\x{9b}[\x30-\x3f]*[\x20-\x2f]*[\x40-\x7e]" + // 8-bit CSI
	"|\\x{9d}[^\x07\\x{9c}]*(?:\x07|\\x{9c})" + // 8-bit OSC (BEL or ST)
	"|[\\x{80}-\\x{9f}]") // lone C1 control bytes

// hasEscape is a cheap gate so clean text skips the full regex.
var hasEscape = regexp.MustCompile("[\x1b\\x{80}-\\x{9f}]")

// sgrPrefix matches a single well-formed 7-bit CSI SGR (color/style) sequence
// at the start of a slice, with a bounded parameter run.
var (
	sgrPrefix       = regexp.MustCompile(`^\x1b\[[0-9;:]{0,64}m`)
	csiPrefix       = regexp.MustCompile(`^\x1b\[[\x30-\x3f]*[\x20-\x2f]*[\x40-\x7e]`)
	oscPrefix       = regexp.MustCompile("(?s)^\\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)")
	strEscapePrefix = regexp.MustCompile("(?s)^\\x1b[PX^_].*?\x1b\\\\")
	anchoredEscape  = regexp.MustCompile("^(?s)(?:" + ansiEscape.String() + ")")
)

// Strip removes ANSI/C1 escape sequences from tool output before it enters
// the LLM prompt and the operator's observation log. Two reasons it matters for
// a pentest conductor:
//
//  1. Hygiene — colored/cursor-control output pollutes the model's context and
//     leads weak models to echo escape bytes back into commands and file writes.
//  2. Safety — escape sequences are a terminal/log-injection vector (a malicious
//     target can emit OSC/CSI to spoof log lines or manipulate a terminal that
//     later renders the output). the orchestrator's threatscan catches invisible unicode; this
//     handles the escape-sequence family.
//
// Clean text (no ESC / C1 byte) returns unchanged via the fast path. The raw
// bytes are untouched in the execution store's audit record — only the agent's
// observation copy is sanitized.
//
// Stripping is applied to a FIXED POINT, not a single pass: removing one escape
// can place two formerly-separated bytes next to each other and form a NEW escape
// (e.g. "\x1b\x1b00" — the inner "\x1b0" is consumed, leaving "\x1b0", itself a
// live escape). A lone ReplaceAllString would leave that residue behind, which
// defeats the whole purpose, since a hostile target can craft overlapping ESC
// bytes specifically to smuggle a sequence through sanitization. We re-scan until
// the output stops changing. Each pass strictly shrinks the string (every
// replacement removes ≥1 byte), so this always terminates; the loop bound is a
// belt-and-suspenders guard against any future non-shrinking edit.
func Strip(s string) string {
	if s == "" || !hasEscape.MatchString(s) {
		return s
	}
	// maxIter is fixed from the ORIGINAL length up front; it must NOT read the
	// shrinking s, or the counter and the length cross before convergence. Each
	// pass removes ≥1 byte, so the original length is a safe upper bound on the
	// number of passes the fixed-point iteration can need.
	for maxIter := len(s); maxIter > 0; maxIter-- {
		stripped := ansiEscape.ReplaceAllString(s, "")
		if stripped == s {
			break
		}
		s = stripped
	}
	return s
}

// KeepStyles preserves well-formed 7-bit SGR (color and text styling) escape
// sequences for terminal display and strips all other escape sequences: OSC
// window titles/hyperlinks, cursor movement/erase CSI, DCS/APC/PM/SOS strings,
// 8-bit C1 controls, truncated/malformed escape prefixes, and SGR 8 (conceal,
// which hides terminal text from the operator).
//
// Do NOT pass its return value to threat scanning or LLM context; use Strip
// for those paths.
func KeepStyles(s string) string {
	if s == "" || !hasEscape.MatchString(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			if keep, next := consumeEscForDisplay(s, i); keep != "" {
				b.WriteString(keep)
				i = next
				continue
			} else {
				i = next
				continue
			}
		}
		if s[i] >= 0x80 {
			r, size := utf8.DecodeRuneInString(s[i:])
			if r >= 0x80 && r <= 0x9f {
				i = consumeC1ForDisplay(s, i, r, size)
				continue
			}
			b.WriteString(s[i : i+size])
			i += size
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func consumeEscForDisplay(s string, i int) (string, int) {
	if i+1 >= len(s) {
		return "", len(s)
	}
	rest := s[i:]
	switch s[i+1] {
	case '[':
		if loc := sgrPrefix.FindStringIndex(rest); loc != nil {
			return filterSGR(rest[:loc[1]]), i + loc[1]
		}
		if loc := csiPrefix.FindStringIndex(rest); loc != nil {
			return "", i + loc[1]
		}
		j := i + 2
		for j < len(s) && s[j] >= 0x20 && s[j] <= 0x3f {
			j++
		}
		return "", j
	case ']':
		if loc := oscPrefix.FindStringIndex(rest); loc != nil {
			return "", i + loc[1]
		}
		j := i + 2
		for j < len(s) && s[j] != '\n' {
			j++
		}
		return "", j
	case 'P', 'X', '^', '_':
		if loc := strEscapePrefix.FindStringIndex(rest); loc != nil {
			return "", i + loc[1]
		}
		j := i + 2
		for j < len(s) && s[j] != '\n' {
			j++
		}
		return "", j
	default:
		if loc := anchoredEscape.FindStringIndex(rest); loc != nil {
			return "", i + loc[1]
		}
		if s[i+1] >= 0x20 && s[i+1] <= 0x2f {
			j := i + 2
			for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
				j++
			}
			return "", j
		}
		return "", i + 1
	}
}

func consumeC1ForDisplay(s string, i int, r rune, size int) int {
	if loc := anchoredEscape.FindStringIndex(s[i:]); loc != nil && loc[1] > size {
		return i + loc[1]
	}
	if r == 0x9b {
		j := i + size
		for j < len(s) && s[j] >= 0x20 && s[j] <= 0x3f {
			j++
		}
		return j
	}
	if r == 0x9d {
		j := i + size
		for j < len(s) && s[j] != '\n' {
			j++
		}
		return j
	}
	return i + size
}

// filterSGR strips SGR 8 (conceal / invisible text) from a well-formed 7-bit
// SGR sequence (including zero-padded, combined, and colon-subparameter forms)
// while preserving color arguments inside 38/48/58 extended color tuples.
// Returns "" when removing conceal leaves no parameters behind.
func filterSGR(seq string) string {
	params := seq[2 : len(seq)-1] // strip leading "\x1b[" and trailing "m"
	if params == "" {
		return seq // ESC[m == reset
	}
	tokens := strings.Split(params, ";")
	kept := make([]string, 0, len(tokens))
	removed := false

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		base, hasColon := sgrBaseCode(tok)
		if !hasColon && (base == 38 || base == 48 || base == 58) && i+1 < len(tokens) {
			mode, modeColon := sgrBaseCode(tokens[i+1])
			if !modeColon && mode == 5 && i+2 < len(tokens) {
				kept = append(kept, tokens[i], tokens[i+1], tokens[i+2])
				i += 2
				continue
			}
			if !modeColon && mode == 2 && i+4 < len(tokens) {
				kept = append(kept, tokens[i], tokens[i+1], tokens[i+2], tokens[i+3], tokens[i+4])
				i += 4
				continue
			}
		}
		if base == 8 {
			removed = true
			continue
		}
		kept = append(kept, tok)
	}
	if !removed {
		return seq
	}
	if len(kept) == 0 {
		return ""
	}
	return "\x1b[" + strings.Join(kept, ";") + "m"
}

// sgrBaseCode parses the leading numeric SGR code before any ':' subparameter.
// Returns -1 when empty (SGR empty param == 0, not 8) or non-numeric.
func sgrBaseCode(tok string) (code int, hasColon bool) {
	if idx := strings.IndexByte(tok, ':'); idx >= 0 {
		hasColon = true
		tok = tok[:idx]
	}
	if tok == "" {
		return -1, hasColon
	}
	n := 0
	for i := 0; i < len(tok); i++ {
		c := tok[i]
		if c < '0' || c > '9' {
			return -1, hasColon
		}
		if n < 10000 {
			n = n*10 + int(c-'0')
		}
	}
	return n, hasColon
}
