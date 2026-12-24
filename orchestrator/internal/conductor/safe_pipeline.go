package conductor

import (
	"slices"
	"strings"
)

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
// read-only-or-append-only, non-network commands from safeLocalBinaries,
// e.g. "cat a.txt b.txt | sort -u > out.txt" or "echo ---; ls -la". This is
// a narrow, deliberate widening of classifyRisk's own allowlist-not-
// blacklist philosophy: a chained shell command is not automatically less
// safe than an unchained one when every command in it individually names a
// program known incapable of reaching the network or spawning arbitrary
// other programs.
//
// A task that auto-approves everything below "high" runs such a chain without
// asking, so a line counts only when plainCommands understands all of it.
// Everything else keeps classifyRisk's critical-by-default floor.
func isSafeLocalPipeline(cmd string) bool {
	commands, ok := plainCommands(cmd)
	if !ok || len(commands) < 2 {
		// A single, unchained command is already classifyRisk's job via
		// simpleCommandPattern; this floor exists specifically for chains.
		return false
	}
	for _, c := range commands {
		if len(c.words) == 0 || !safeLocalBinaries[c.words[0]] || startsProgram(c) {
			return false
		}
	}
	return true
}

// programOptions are the options with which a program of safeLocalBinaries does
// run another one after all. sort accepts every unambiguous prefix of
// --compress-program, and --co is the shortest.
var programOptions = map[string][]string{
	"rg":   {"--pre", "--hostname-bin"},
	"sort": {"--co"},
}

func startsProgram(c plainCommand) bool {
	name, args := c.words[0], c.words[1:]
	if name == "ip" {
		return !ipOnlyShows(args)
	}
	options, risky := programOptions[name]
	if !risky {
		return false
	}
	// "rg *" takes a file named --pre=x for an option.
	return c.optionGlob || slices.ContainsFunc(args, func(arg string) bool {
		return slices.ContainsFunc(options, func(option string) bool {
			return strings.HasPrefix(arg, option)
		})
	})
}

var (
	ipDisplayOptions = []string{"-4", "-6", "-s", "-d", "-o", "-j", "-p", "-br", "-brief", "-c", "-color"}
	ipObjects        = []string{"a", "addr", "address", "l", "link", "r", "route", "ru", "rule", "n", "neigh", "neighbor", "neighbour"}
	ipReadVerbs      = []string{"show", "list", "ls", "get"}
)

// ipOnlyShows reports whether the arguments of ip only display something. ip
// abbreviates freely ("ip net exec" starts a program), so what it may do is
// listed here and not what it must not do.
func ipOnlyShows(args []string) bool {
	for len(args) > 0 && slices.Contains(ipDisplayOptions, args[0]) {
		args = args[1:]
	}
	if len(args) == 0 || !slices.Contains(ipObjects, args[0]) {
		return false
	}
	return len(args) == 1 || slices.Contains(ipReadVerbs, args[1])
}

// plainCommand is one command of a line: its words as bash passes them on, with
// quotes removed and without redirections.
type plainCommand struct {
	words []string
	// optionGlob is set when an unquoted wildcard can become an option: bash
	// replaces it with file names, and those may start with a dash.
	optionGlob bool
}

// networkFiles are no files: bash opens a connection for them.
var networkFiles = []string{"/dev/tcp/", "/dev/udp/"}

// plainCommands takes a line apart at &&, ||, ;, | and line breaks, the way bash
// does. ok is false as soon as the line holds anything whose meaning is not
// modelled here: escapes, expansions, substitutions, comments, subshells,
// functions, brace lists, here-documents, background jobs, an open quote or a
// redirection to the network. Inside single quotes all of that is plain text;
// inside double quotes only expansions and escapes are not.
func plainCommands(line string) (commands []plainCommand, ok bool) {
	var (
		current  plainCommand
		word     strings.Builder
		inWord   bool // also true for an empty quoted word
		redirect bool // the next word is the file of a redirection
		quote    rune
	)
	endWord := func() bool {
		if !inWord {
			return true
		}
		text := word.String()
		word.Reset()
		inWord = false
		if !redirect {
			current.words = append(current.words, text)
			return true
		}
		redirect = false
		return !slices.ContainsFunc(networkFiles, func(prefix string) bool {
			return strings.HasPrefix(text, prefix)
		})
	}
	endCommand := func() bool {
		if !endWord() || redirect {
			return false
		}
		commands = append(commands, current)
		current = plainCommand{}
		return true
	}

	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		doubled := i+1 < len(runes) && runes[i+1] == r
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == '"' && (r == '$' || r == '`' || r == '\\' && escapes(runes[i+1:])):
			return nil, false
		case quote != 0:
			word.WriteRune(r)
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			if !endWord() {
				return nil, false
			}
		case r == ';' || r == '\n' || r == '|' || (r == '&' && doubled):
			if !endCommand() {
				return nil, false
			}
			if doubled && (r == '|' || r == '&') {
				i++
			}
		case r == '>' || r == '<':
			if endsInDescriptor(string(runes[:i])) {
				word.Reset()
				inWord = false
			}
			if (doubled && r == '<') || !endWord() || redirect {
				return nil, false
			}
			redirect = true
			if doubled {
				i++
			}
		case strings.ContainsRune("\\$`#&(){}\r", r):
			return nil, false
		default:
			if strings.ContainsRune("*?[", r) && (word.Len() == 0 || strings.HasPrefix(word.String(), "-")) {
				current.optionGlob = true
			}
			word.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 || !endCommand() {
		return nil, false
	}
	return commands, true
}

// escapes reports whether a backslash inside double quotes, followed by rest,
// is more than a plain character.
func escapes(rest []rune) bool {
	return len(rest) == 0 || strings.ContainsRune("\\$`\"\n", rest[0])
}

// endsInDescriptor reports whether text, the line up to a redirection, ends in
// the number of a file descriptor, like the 2 of "2>file". It belongs to the
// redirection and is no argument.
func endsInDescriptor(text string) bool {
	rest := strings.TrimRight(text, "0123456789")
	return rest != text && (rest == "" || strings.ContainsRune(" \t\n;|&", rune(rest[len(rest)-1])))
}
