package conductor

import (
	"regexp"
	"strings"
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

var (
	// commandEnd is what separates one simple command from the next, including the
	// start of a substitution or a subshell.
	commandEnd = regexp.MustCompile("&&|\\|\\|?|[;&\n\r(){}`]")
	ifsVar     = regexp.MustCompile(`\$\{?IFS\}?`)
)

// simpleCommands takes a shell line apart into the commands it runs. Quoting is
// removed first, because the shell removes it too: it hides nothing from bash
// whether a command is written rm, 'rm', r\m or bash -c "rm". Text that is only
// printed is read as a command as well; asking once too often is the safe side.
func simpleCommands(cmd string) []string {
	cmd = ifsVar.ReplaceAllString(cmd, " ")
	bare := strings.NewReplacer(`"`, "", "'", "", `\`, "").Replace(cmd)
	spaced := strings.NewReplacer(`"`, " ", "'", " ", `\`, "").Replace(cmd)
	commands := commandEnd.Split(bare, -1)
	if spaced != bare {
		// bash -c"rm -rf x": without the quote the option and the command merge.
		commands = append(commands, commandEnd.Split(spaced, -1)...)
	}
	return commands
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
