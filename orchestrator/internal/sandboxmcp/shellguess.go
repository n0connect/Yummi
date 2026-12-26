package sandboxmcp

import (
	"strings"

	"github.com/n0connect/yummi/shared/toolspec"
)

// CallFromShell recognises a command line that names a cataloged tool, such as
// "term_open --label check1", and returns the call it means. Models that know the
// tools still like to write them this way, and no shell can run them. ok is false
// for every other command. Quotes are only stripped around a value: a wrong
// argument is refused by the tool itself, with its reason.
func CallFromShell(command string) (tool string, args map[string]any, ok bool) {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return "", nil, false
	}
	if _, known := toolspec.Lookup(fields[0]); !known {
		return "", nil, false
	}
	args = map[string]any{}
	for i := 1; i < len(fields); i++ {
		flag, isFlag := strings.CutPrefix(fields[i], "--")
		if !isFlag {
			continue
		}
		if name, value, assigned := strings.Cut(flag, "="); assigned {
			args[name] = strings.Trim(value, `"'`)
		} else if i+1 < len(fields) && !strings.HasPrefix(fields[i+1], "--") {
			i++
			args[flag] = strings.Trim(fields[i], `"'`)
		} else {
			args[flag] = true
		}
	}
	return fields[0], args, true
}
