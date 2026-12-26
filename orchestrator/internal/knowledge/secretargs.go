package knowledge

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// secretargs.go finds the credentials that no option or name announces: what is
// piped into a password prompt, and the passwords that are plain arguments.

var (
	// passwordReaders read a password from their input.
	passwordReaders = []string{"su", "passwd", "chpasswd", "smbpasswd"}
	// searchTools take such a name as a pattern.
	searchTools = []string{"grep", "egrep", "fgrep", "rg"}
	// compoundWords open a command that reaches over several simple ones.
	compoundWords = []string{"while", "until", "for", "if", "case"}
	// sudoStdin is the option that makes sudo read its password from the pipe.
	sudoStdin = regexp.MustCompile(`^(-[A-Za-z]*S[A-Za-z]*|--stdin)$`)
	echoFlag  = regexp.MustCompile(`^-[neE]+$`)
)

// positionalSecrets returns the start of every word that is a credential by its
// place. ok is false when a password is fed in a form that cannot be followed:
// into a pipe, only direct echo and printf stages can be.
func positionalSecrets(words []commandWord) (map[int]bool, bool) {
	hidden := map[int]bool{}
	var pipeline [][]commandWord
	commands := simpleCommands(words)
	// A here-document holds the password on lines of its own, and may reach the
	// reader through a file.
	if slices.ContainsFunc(commands, readsPassword) && slices.ContainsFunc(commands, hasHereDocument) {
		return nil, false
	}
	for i, command := range commands {
		if !command[0].piped {
			pipeline = nil
		}
		// The reader of a group or a loop may stand in any later command.
		if command[0].piped && opensGroup(command[0]) && slices.ContainsFunc(commands[i:], readsPassword) {
			return nil, false
		}
		if readsPassword(command) {
			if slices.ContainsFunc(command, substitutesProcess) {
				return nil, false
			}
			if command[0].piped {
				if slices.ContainsFunc(pipeline, isNotDirectPrint) {
					return nil, false
				}
				hidePrinted(pipeline, hidden)
			}
		}
		hideNetPassword(command, hidden)
		hideCommunity(command, hidden)
		pipeline = append(pipeline, command)
	}
	return hidden, true
}

func readsPassword(command []commandWord) bool {
	if slices.Contains(searchTools, path.Base(command[0].text)) {
		return false // the name of a reader is only what it looks for
	}
	var fields []string
	for _, w := range command {
		for _, f := range strings.Fields(w.text) {
			fields = append(fields, strings.Trim(f, "(){}"))
		}
	}
	sudo := slices.ContainsFunc(fields, func(f string) bool { return path.Base(f) == "sudo" })
	return slices.ContainsFunc(fields, func(f string) bool {
		return sudo && sudoStdin.MatchString(f) ||
			!strings.HasPrefix(f, "/etc/") && slices.Contains(passwordReaders, path.Base(f))
	})
}

func opensGroup(w commandWord) bool {
	return strings.HasPrefix(w.text, "(") || strings.HasPrefix(w.text, "{") || slices.Contains(compoundWords, w.text)
}

func hasHereDocument(command []commandWord) bool {
	return slices.ContainsFunc(command, func(w commandWord) bool {
		return strings.Contains(strings.ReplaceAll(w.text, "<<<", ""), "<<")
	})
}

// substitutesProcess reports input from the output of another command, "<(...)".
func substitutesProcess(w commandWord) bool {
	return w.quote == 0 && strings.Contains(w.text, "<(")
}

// isNotDirectPrint reports a pipeline stage that is more than one echo or printf,
// such as another tool or the end of a group.
func isNotDirectPrint(command []commandWord) bool {
	name := path.Base(command[0].text)
	return name != "echo" && name != "printf" ||
		slices.ContainsFunc(command, func(w commandWord) bool {
			return w.quote == 0 && strings.ContainsAny(w.text, "(){}")
		})
}

// hidePrinted hides what the echo and printf stages of a pipeline write.
func hidePrinted(pipeline [][]commandWord, hidden map[int]bool) {
	for _, command := range pipeline {
		for _, w := range command[1:] {
			if !echoFlag.MatchString(w.text) {
				hidden[w.start] = true
			}
		}
	}
}

// hideNetPassword hides the password in "net user NAME PASSWORD".
func hideNetPassword(command []commandWord, hidden map[int]bool) {
	for i := 0; i+1 < len(command); i++ {
		name := strings.ToLower(path.Base(command[i].text))
		if (name != "net" && name != "net.exe" && name != "net1") || !strings.EqualFold(command[i+1].text, "user") {
			continue
		}
		var plain []commandWord
		for _, w := range command[i+2:] {
			if !strings.HasPrefix(w.text, "/") && !strings.HasPrefix(w.text, "-") && !strings.EqualFold(w.text, "add") {
				plain = append(plain, w)
			}
		}
		if len(plain) > 1 {
			hidden[plain[1].start] = true
		}
		return
	}
}

// hideCommunity hides the community in "onesixtyone HOST COMMUNITY".
func hideCommunity(command []commandWord, hidden map[int]bool) {
	at := slices.IndexFunc(command, func(w commandWord) bool { return path.Base(w.text) == "onesixtyone" })
	if at < 0 {
		return
	}
	plain := 0
	for i := at + 1; i < len(command); i++ {
		switch text := command[i].text; {
		case slices.Contains([]string{"-c", "-i", "-o", "-w", "-p"}, text):
			i++ // the value of the option
		case !strings.HasPrefix(text, "-"):
			if plain++; plain == 2 {
				hidden[command[i].start] = true
			}
		}
	}
}

// hereString splits a word at an unquoted "<<<".
func hereString(raw string) (operator, value string, found bool) {
	at := strings.Index(raw, "<<<")
	if at < 0 || strings.ContainsAny(raw[:at], `'"\`) {
		return "", "", false
	}
	return raw[:at+3], raw[at+3:], true
}
