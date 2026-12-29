package conductor

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// The destructive floor is a second, independent risk floor for a gap that
// classifyRisk deliberately does not cover: its allowlist only judges shell SHAPE
// (no chaining, redirection or substitution), not meaning, so "rm -rf /" and
// "dd of=/dev/sda" pass it exactly like "ls -la". A match forces an approval in
// every mode, whatever risk the model declared.
//
// It covers a small, deliberately narrow set of irreversible commands and is NOT
// a danger blacklist: everything else stays the model's judgment call. It reads
// commands, not intentions. A script or an encoded payload that deletes files is
// not recognized, and is bounded by the sandbox instead.

// destructiveRule matches one simple command of a shell line.
type destructiveRule struct {
	risk, label string
	matches     func(command string) bool
}

var destructiveRules = []destructiveRule{
	{"high", "recursive force delete (rm -rf)", all(program("rm"), flag("r", "recursive"), flag("f", "force"))},
	{"high", "bulk delete (find -delete)", all(program("find"), pattern(`\s-delete(\s|$)|\s-(exec|execdir|ok|okdir)\s+(\S*/)?rm(\s|$)`))},
	{"high", "bulk delete (xargs rm)", all(program("xargs"), program("rm"))},
	{"critical", "raw write to a block device (dd of=/dev/...)", all(program("dd"), pattern(`\bof=/dev/`))},
	{"critical", "filesystem creation on a device (mkfs)", pattern(`(^|\s)(\S*/)?mkfs(\.\w+)?(\s|$).*/dev/`)},
	{"critical", "erasing a block device", all(program("wipefs|blkdiscard"), pattern(`/dev/`))},
	{"critical", "raw write to a block device (> /dev/...)", pattern(`>\s*/dev/(sd|hd|vd|xvd|nvme|mmcblk|disk|dm-|loop)`)},
	{"high", "secure erase (shred)", program("shred")},
	{"high", "zero-length file truncation (truncate -s 0)", all(program("truncate"), pattern(`(^|\s)(-s\s*0|--size(=|\s+)0)(\s|$)`))},
	{"high", "permission wipe (chmod 000)", all(program("chmod"), pattern(`(^|\s)0?000(\s|$)`))},
	{"high", "scripted recursive/file delete (python rmtree/remove)", all(program("python|python3"), pattern(`shutil\.rmtree|os\.(remove|unlink|rmdir)`))},
}

// destructiveFloor returns the least risk cmd has to be shown with and why, or
// ("", "") when no rule matches.
func destructiveFloor(cmd string) (risk, label string) {
	for _, command := range simpleCommands(cmd) {
		for _, rule := range destructiveRules {
			if rule.matches(command) && (risk == "" || maxRisk(risk, rule.risk) != risk) {
				risk, label = rule.risk, rule.label
			}
		}
	}
	return risk, label
}

const maxDestructiveDepth = 4

// simpleCommands parses a shell line with mvdan.cc/sh/v3 into its individual
// simple commands, unquoting words (including r\m, 'rm', $IFS) and recursing
// into nested shell invocations (e.g. bash -c "rm -rf ...") and heredocs so
// shell syntax cannot hide a destructive command. If a fragment is not valid
// bash syntax, it falls back to inspecting the unquoted text fail-closed.
func simpleCommands(cmd string) []string {
	var out []string
	collectDestructiveCommands(cmd, 0, &out)
	return out
}

func collectDestructiveCommands(cmd string, depth int, out *[]string) {
	if depth > maxDestructiveDepth || strings.TrimSpace(cmd) == "" {
		return
	}
	parser := syntax.NewParser(syntax.Variant(syntax.LangBash))
	file, err := parser.Parse(strings.NewReader(cmd), "")
	if err != nil {
		// Fail closed on unparseable shell fragments.
		*out = append(*out, stripQuotesFallback(cmd))
		return
	}

	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.CallExpr:
			if len(n.Args) == 0 {
				return true
			}
			words := make([]string, 0, len(n.Args))
			for i, arg := range n.Args {
				text := renderDestructiveWord(arg)
				words = append(words, text)
				if nested := nestedShellPayload(n.Args, i, text); nested != "" {
					collectDestructiveCommands(nested, depth+1, out)
				}
			}
			*out = append(*out, strings.Join(words, " "))
		case *syntax.Redirect:
			if isWriteRedirect(n.Op) && n.Word != nil {
				*out = append(*out, "> "+renderDestructiveWord(n.Word))
			}
			if n.Hdoc != nil {
				collectDestructiveCommands(renderDestructiveWord(n.Hdoc), depth+1, out)
			}
		}
		return true
	})
}

func isWriteRedirect(op syntax.RedirOperator) bool {
	switch op {
	case syntax.RdrOut, syntax.AppOut, syntax.RdrInOut, syntax.RdrClob, syntax.RdrAll, syntax.AppAll:
		return true
	default:
		return false
	}
}

// nestedShellPayload returns any command string embedded inside an argument
// (such as bash -c "rm -rf ...", bash -ec "rm -rf ...", bash -c"rm -rf ...", or eval "...").
func nestedShellPayload(args []*syntax.Word, idx int, rendered string) string {
	if idx == 0 {
		return ""
	}
	prog := baseProgram(renderDestructiveWord(args[0]))
	// Separate flag and payload: bash -c "rm -rf /", bash -ec "rm -rf /", sh -e -c "..."
	prev := renderDestructiveWord(args[idx-1])
	if isShellCommandFlag(prev) {
		return rendered
	}
	// Attached flag and payload: bash -c"rm -rf /"
	if strings.HasPrefix(rendered, "-c") && len(rendered) > 2 {
		return strings.TrimSpace(rendered[2:])
	}
	// eval "..."
	if prog == "eval" {
		return rendered
	}
	return ""
}

// isShellCommandFlag matches -c as well as combined short flags containing c
// (e.g. -lc, -ic, -ec, -euc, -xc).
func isShellCommandFlag(flag string) bool {
	if len(flag) < 2 || flag[0] != '-' || strings.HasPrefix(flag, "--") {
		return false
	}
	letters := flag[1:]
	hasC := false
	for i := 0; i < len(letters); i++ {
		ch := letters[i]
		if ch < 'a' || ch > 'z' {
			return false
		}
		if ch == 'c' {
			hasC = true
		}
	}
	return hasC
}

func baseProgram(s string) string {
	if idx := strings.LastIndexByte(s, '/'); idx >= 0 {
		return s[idx+1:]
	}
	return s
}

func renderDestructiveWord(w *syntax.Word) string {
	if w == nil {
		return ""
	}
	var b strings.Builder
	for _, part := range w.Parts {
		appendDestructivePart(&b, part)
	}
	return b.String()
}

func appendDestructivePart(b *strings.Builder, part syntax.WordPart) {
	switch p := part.(type) {
	case *syntax.Lit:
		b.WriteString(unescapeBashLit(p.Value))
	case *syntax.SglQuoted:
		b.WriteString(p.Value)
	case *syntax.DblQuoted:
		for _, inner := range p.Parts {
			appendDestructivePart(b, inner)
		}
	case *syntax.ParamExp:
		if p.Param != nil && p.Param.Value == "IFS" {
			b.WriteByte(' ')
		}
	}
}

func unescapeBashLit(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

var ifsFallback = regexp.MustCompile(`\$\{?IFS\}?`)

func stripQuotesFallback(cmd string) string {
	cmd = ifsFallback.ReplaceAllString(cmd, " ")
	return strings.NewReplacer(`"`, " ", "'", " ", `\`, "").Replace(cmd)
}

func all(conditions ...func(string) bool) func(string) bool {
	return func(command string) bool {
		for _, holds := range conditions {
			if !holds(command) {
				return false
			}
		}
		return true
	}
}

func pattern(expr string) func(string) bool {
	return regexp.MustCompile(`(?i)` + expr).MatchString
}

// program matches a program by name, with or without a path.
func program(names string) func(string) bool {
	return pattern(`(^|\s)(\S*/)?(` + names + `)(\s|$)`)
}

// flag matches a short flag, also inside a group like -rf, or its long form.
func flag(short, long string) func(string) bool {
	return pattern(`(^|\s)(-[a-z]*` + short + `[a-z]*|--` + long + `)(\s|$)`)
}
