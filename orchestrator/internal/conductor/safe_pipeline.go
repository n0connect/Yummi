package conductor

import "strings"

// safeLocalBinaries is the set of programs a chained pipeline's segments may
// invoke to qualify for isSafeLocalPipeline's floor below. Deliberately
// excludes anything that can itself execute arbitrary code via its own
// arguments even though it's common in real recon pipelines: awk (its
// system() function runs a shell command), sed (GNU sed's "e" command/flag
// does the same), find (-exec/-delete), xargs, env, eval, and any shell or
// language interpreter. Those stay on classifyRisk's existing critical-by-
// default floor unchanged — this list only covers programs with no such
// escape hatch.
var safeLocalBinaries = map[string]bool{
	"cat": true, "sort": true, "uniq": true, "grep": true, "egrep": true, "fgrep": true,
	"rg": true, "wc": true, "head": true, "tail": true, "echo": true, "cut": true,
	"tr": true, "jq": true, "tee": true, "basename": true, "dirname": true,
	"mkdir": true, "touch": true, "ls": true, "pwd": true, "cd": true, "which": true,
	"true": true, "false": true, "date": true, "stat": true, "file": true,
	"md5sum": true, "sha1sum": true, "sha256sum": true,
	// Read-only system/network info display — same no-escape-hatch bar as the
	// set above (no -exec, no embedded interpreter, no arbitrary-code
	// argument), just a different domain (local host/network state instead of
	// local files). Live-observed false positives this closes: an operator
	// running Yummi with a capable model under auto-approve had to manually
	// click through "ip addr show | grep inet" and "ps aux | grep ..." as
	// "critical" — alert-fatigue noise for commands that read nothing a local
	// `ip addr`/`ps` call wouldn't already show unchained. Deliberately still
	// excludes `env`/`printenv` (can leak secrets into the model's context,
	// see this var's own doc comment on why env stays off this list) and any
	// network client (curl/wget/nc/...) — those keep their existing
	// case-by-case risk treatment unchanged.
	"ip": true, "ss": true, "ps": true, "who": true, "w": true, "uname": true,
	"hostname": true, "arp": true, "netstat": true, "ifconfig": true, "route": true,
	"id": true, "whoami": true, "uptime": true, "df": true, "free": true,
	"lsof": true, "getent": true, "nproc": true,
}

// isSafeLocalPipeline reports whether cmd is a chain of ONLY local,
// read-only-or-append-only, non-network commands from safeLocalBinaries —
// e.g. "cat a.txt b.txt | sort -u > out.txt" or "echo ---; ls -la". This is
// a narrow, deliberate widening of classifyRisk's own allowlist-not-
// blacklist philosophy: a chained shell command is not automatically less
// safe than an unchained one when every segment individually names a
// program known incapable of reaching the network or spawning arbitrary
// other programs. Redirection (">"/">>") is allowed within a segment — it
// opens a file, it doesn't execute anything — but command/process
// substitution and background execution are refused outright, because the
// shell evaluates those before any "safe" command in the pipeline ever
// runs, regardless of which binaries are named. Anything this function
// doesn't confidently recognize — including a single unrecognized binary,
// or an unquoted-vs-quoted ambiguity it can't resolve — falls through to
// classifyRisk's existing critical-by-default floor unchanged; this is a
// discount on the risk BADGE only, see classifyRisk's own doc comment for
// what it does and does not affect.
func isSafeLocalPipeline(cmd string) bool {
	if strings.Contains(cmd, "$(") || strings.Contains(cmd, "`") ||
		strings.Contains(cmd, "<(") || strings.Contains(cmd, ">(") {
		return false
	}
	segments, bareAmpersand := splitUnquotedPipeline(cmd)
	if bareAmpersand || len(segments) < 2 {
		// A single, unchained segment is already classifyRisk's job via
		// simpleCommandPattern — this floor exists specifically for chains.
		// A bare "&" (background execution) is refused outright.
		return false
	}
	for _, seg := range segments {
		fields := strings.Fields(seg)
		if len(fields) == 0 || !safeLocalBinaries[fields[0]] || startsProgram(fields) {
			return false
		}
	}
	return true
}

// programArgs are the few ways a program of safeLocalBinaries does run another
// one after all. GNU tools accept any unambiguous prefix of a long option, hence
// the shortened --compress-program.
var programArgs = map[string][]string{
	"rg":   {"--pre"},
	"sort": {"--comp"},
	"ip":   {"netns", "-b", "vrf"},
}

func startsProgram(fields []string) bool {
	for _, arg := range fields[1:] {
		for _, prefix := range programArgs[fields[0]] {
			if strings.HasPrefix(arg, prefix) {
				return true
			}
		}
	}
	return false
}

// splitUnquotedPipeline splits cmd into segments at &&, ||, ;, | and line breaks — but
// only when those characters appear outside a '...'/"..." span, mirroring
// hasUnquotedShellMetachar's own quote tracking (validator_fuzz_test.go) so
// a literal operator character inside a quoted argument (e.g. grep "a|b")
// is never mistaken for a real chain boundary — a bug the fuzzer caught in
// an earlier, quote-blind version of this split. Text from an unquoted ">"
// to the next real separator (a redirection target) is dropped from its
// segment rather than treated as a new pipeline stage — the target is a
// file path, not a command, but any operator characters INSIDE it must
// still respect quoting, which is why this drop happens in the same
// quote-tracking pass rather than as a separate naive string operation.
// Also reports whether a standalone "&" (background execution) was found
// outside quotes.
func splitUnquotedPipeline(cmd string) (segments []string, bareAmpersand bool) {
	var current strings.Builder
	inSingle, inDouble, inRedirectTarget := false, false, false
	runes := []rune(cmd)
	flush := func() {
		segments = append(segments, strings.TrimSpace(current.String()))
		current.Reset()
		inRedirectTarget = false
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\'' && !inDouble:
			inSingle = !inSingle
		case r == '"' && !inSingle:
			inDouble = !inDouble
		case inSingle || inDouble:
			if !inRedirectTarget {
				current.WriteRune(r)
			}
			continue
		case r == '&' && i+1 < len(runes) && runes[i+1] == '&':
			flush()
			i++
			continue
		case r == '|' && i+1 < len(runes) && runes[i+1] == '|':
			flush()
			i++
			continue
		case r == '&':
			bareAmpersand = true
		// A line break ends a command exactly like ";" does.
		case r == ';' || r == '|' || r == '\n' || r == '\r':
			flush()
			continue
		case r == '>':
			inRedirectTarget = true
			continue
		}
		if !inRedirectTarget && r != '\'' && r != '"' {
			current.WriteRune(r)
		}
	}
	flush()
	return segments, bareAmpersand
}
