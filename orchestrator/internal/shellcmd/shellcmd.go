// Package shellcmd reads a shell line the way a shell will run it: without quotes and
// escapes, and together with the commands that it hands to a further shell.
//
// It reads text and runs nothing, so it cannot see what exists only while the line
// runs: the value of a variable, the output of a command, a script file, an encoded
// payload. Whoever guards something with it needs a second line of defence.
package shellcmd

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

// maxDepth is how many shells inside each other are read.
const maxDepth = 4

var (
	shells = []string{"ash", "bash", "dash", "fish", "ksh", "mksh", "rbash", "sh", "zsh"}
	// joiners run their arguments, joined with spaces, as a new shell line.
	joiners = []string{"eval", "parallel", "watch"}
	// launchers run the program that their arguments name.
	launchers = []string{"env", "nice", "nohup", "proxychains", "proxychains4", "stdbuf", "sudo", "time", "timeout", "xargs"}
	// networkFiles are the names that Bash takes for a connection.
	networkFiles = []string{"/dev/tcp/", "/dev/udp/"}
	// launcherArgument matches the duration or number that a launcher takes first.
	launcherArgument = regexp.MustCompile(`^\d+[smhd]?$`)
	// commandOption matches -c, also in a group such as -ec.
	commandOption = regexp.MustCompile(`^-[A-Za-z]*c[A-Za-z]*$`)
	// printed turns the escapes of echo -e and printf into what they print.
	printed = strings.NewReplacer(`\n`, "\n", `\t`, "\t")
)

// Parse reads command as Bash.
func Parse(command string) (*syntax.File, error) {
	return syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
}

// Walk visits every node of command and of the commands nested in it. What is no
// valid Bash, or nested too deeply, goes to unread as it stands.
func Walk(command string, visit func(syntax.Node), unread func(text string)) {
	seen := map[string]bool{}
	texts := []string{command}
	for depth := 0; len(texts) > 0; depth++ {
		var nested []string
		for _, text := range texts {
			if seen[text] {
				continue // one text can be nested in several ways
			}
			seen[text] = true
			file, err := Parse(text)
			if err != nil || depth > maxDepth {
				unread(text)
				continue
			}
			nested = append(nested, walkFile(file, visit)...)
		}
		texts = nested
	}
}

// walkFile visits the nodes of file and returns the commands nested in it.
func walkFile(file *syntax.File, visit func(syntax.Node)) []string {
	var nested []string
	var piped uint // where the text that is piped into a shell ends
	syntax.Walk(file, func(node syntax.Node) bool {
		if node == nil {
			return true
		}
		visit(node)
		switch n := node.(type) {
		case *syntax.BinaryCmd:
			if (n.Op == syntax.Pipe || n.Op == syntax.PipeAll) && readsCommands(n.Y) {
				piped = max(piped, n.X.End().Offset())
			}
		case *syntax.CallExpr:
			words := Words(n)
			nested = append(nested, handedOver(words)...)
			if n.Pos().Offset() < piped {
				for _, word := range words {
					nested = append(nested, printed.Replace(word))
				}
			}
		case *syntax.Redirect:
			nested = append(nested, HereText(n))
		}
		return true
	})
	return nested
}

// readsCommands reports whether stmt is a shell that runs what is piped into it.
func readsCommands(stmt *syntax.Stmt) bool {
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	return ok && slices.Contains(shells, Program(call)) && !slices.ContainsFunc(Words(call), commandOption.MatchString)
}

// handedOver returns the arguments that are commands themselves. To a shell -c is only
// a switch: options may still follow it, and the command is the first word after them.
// So every later word of a shell counts. Other programs, such as su, take the command
// as the value of -c.
func handedOver(words []string) []string {
	var commands []string
	inShell, inCommand := false, false
	for i, word := range words {
		name := path.Base(word)
		switch {
		case inCommand || i > 0 && commandOption.MatchString(words[i-1]):
			commands = append(commands, word)
		case slices.Contains(joiners, name):
			return append(commands, strings.Join(words[i+1:], " "))
		case strings.HasPrefix(word, "-c"):
			commands = append(commands, strings.TrimPrefix(word, "-c"))
		}
		inShell = inShell || slices.Contains(shells, name)
		inCommand = inCommand || inShell && commandOption.MatchString(word)
	}
	return commands
}

// Program returns the program that call runs, behind launchers such as sudo. It is ""
// when only the shell knows, as for a variable.
func Program(call *syntax.CallExpr) string {
	for _, text := range Words(call) {
		if text == "" {
			return ""
		}
		word := path.Base(text)
		isArgument := strings.HasPrefix(word, "-") || strings.Contains(word, "=") || launcherArgument.MatchString(word)
		if !slices.Contains(launchers, word) && !isArgument {
			return word
		}
	}
	return ""
}

// Words returns the program and the arguments of call.
func Words(call *syntax.CallExpr) []string {
	words := make([]string, 0, len(call.Args))
	for _, arg := range call.Args {
		if text := Text(arg); slices.ContainsFunc(arg.Parts, isSeparator) {
			words = append(words, strings.Fields(text)...)
		} else {
			words = append(words, text)
		}
	}
	return words
}

// Text returns word without its quotes and escapes, and without what only the shell knows.
func Text(word *syntax.Word) string {
	if word == nil {
		return ""
	}
	var b strings.Builder
	writeParts(&b, word.Parts, false)
	return b.String()
}

// HereText returns the here-document or here-string that r feeds to a program, or "".
func HereText(r *syntax.Redirect) string {
	if r.Hdoc != nil {
		var b strings.Builder
		writeParts(&b, r.Hdoc.Parts, true)
		return b.String()
	}
	if r.Op == syntax.WordHdoc {
		return Text(r.Word)
	}
	return ""
}

// NetworkHost returns the host behind a file such as /dev/tcp/host/80. A redirection to
// one opens a connection in Bash.
func NetworkHost(file string) (host string, ok bool) {
	for _, prefix := range networkFiles {
		if rest, found := strings.CutPrefix(file, prefix); found {
			host, _, _ = strings.Cut(rest, "/")
			return host, true
		}
	}
	return "", false
}

func writeParts(b *strings.Builder, parts []syntax.WordPart, quoted bool) {
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
			writeUnescaped(b, p.Value, quoted)
		case *syntax.SglQuoted:
			b.WriteString(singleQuoted(p))
		case *syntax.DblQuoted:
			writeParts(b, p.Parts, true)
		case *syntax.ParamExp:
			if isSeparator(p) {
				b.WriteByte(' ')
			}
		}
	}
}

// writeUnescaped writes lit without its escapes. Between double quotes a backslash
// escapes only a few characters.
func writeUnescaped(b *strings.Builder, lit string, quoted bool) {
	for i := 0; i < len(lit); i++ {
		if lit[i] == '\\' && i+1 < len(lit) && (!quoted || strings.IndexByte("$`\"\\\n", lit[i+1]) >= 0) {
			i++
			if lit[i] == '\n' {
				continue // the line goes on
			}
		}
		b.WriteByte(lit[i])
	}
}

func singleQuoted(q *syntax.SglQuoted) string {
	if q.Dollar { // $'\x41'
		if text, err := expand.Literal(nil, &syntax.Word{Parts: []syntax.WordPart{q}}); err == nil {
			return text
		}
	}
	return q.Value
}

// isSeparator reports $IFS, which stands for a space.
func isSeparator(part syntax.WordPart) bool {
	p, ok := part.(*syntax.ParamExp)
	return ok && p.Param != nil && p.Param.Value == "IFS"
}
