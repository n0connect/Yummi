package conductor

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/n0connect/yummi/orchestrator/internal/shellcmd"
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

// simpleCommands returns every simple command of a shell line as plain text, those of
// nested shells and here-documents included, so that shell syntax cannot hide a
// destructive one. Text that is not valid Bash is judged without its quotes.
func simpleCommands(cmd string) []string {
	var out []string
	shellcmd.Walk(cmd, func(node syntax.Node) {
		switch n := node.(type) {
		case *syntax.CallExpr:
			out = append(out, strings.Join(shellcmd.Words(n), " "))
		case *syntax.Redirect:
			if isWriteRedirect(n.Op) {
				out = append(out, "> "+shellcmd.Text(n.Word))
			}
		}
	}, func(text string) { out = append(out, withoutQuotes(text)...) })
	return out
}

func isWriteRedirect(op syntax.RedirOperator) bool {
	switch op {
	case syntax.RdrOut, syntax.AppOut, syntax.RdrInOut, syntax.RdrClob, syntax.RdrAll, syntax.AppAll:
		return true
	default:
		return false
	}
}

var ifsFallback = regexp.MustCompile(`\$\{?IFS\}?`)

// withoutQuotes returns text that cannot be parsed in two forms, because a quote can
// stand between two words, as other punctuation does (-c"rm, qq(rm), or inside one (r"m").
func withoutQuotes(text string) []string {
	text = ifsFallback.ReplaceAllString(text, " ")
	return []string{
		strings.NewReplacer(`"`, " ", "'", " ", "`", " ", "(", " ", ")", " ", "{", " ", "}", " ", "[", " ", "]", " ",
			",", " ", ";", " ", "|", " ", "&", " ", `\`, "").Replace(text),
		strings.NewReplacer(`"`, "", "'", "", `\`, "").Replace(text),
	}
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
