package scope

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Programs that do not decide what a command prints.
var (
	// launchers run the program that their arguments name.
	launchers = []string{"env", "nice", "nohup", "proxychains", "proxychains4", "stdbuf", "sudo", "time", "timeout", "xargs"}
	// filters pass on a part of what is piped into them.
	filters = []string{"awk", "column", "cut", "egrep", "grep", "head", "sed", "sort", "tail", "tee", "tr", "uniq"}
	// quiet programs print nothing, or only what the caller wrote.
	quiet = []string{"cd", "echo", "export", "mkdir", "printf", "set", "sleep", "touch", "true"}
)

// launcherArgument matches the duration or number that a launcher takes first.
var launcherArgument = regexp.MustCompile(`^\d+[smhd]?$`)

// OutputProgram returns the one program whose output command shows: nmap for
// "nmap -sV host | tee scan.txt". It is "" when several programs write it or when
// that cannot be told, so a caller may trust the format but never the content.
func OutputProgram(command string) string {
	file, err := parse(command)
	if err != nil {
		return ""
	}
	var writers []string
	for _, stmt := range file.Stmts {
		writers = append(writers, writersOf(stmt)...)
	}
	writers = slices.DeleteFunc(writers, func(name string) bool { return slices.Contains(quiet, name) })
	slices.Sort(writers)
	if writers = slices.Compact(writers); len(writers) != 1 {
		return ""
	}
	return writers[0]
}

// writersOf returns the programs that write what stmt shows.
func writersOf(stmt *syntax.Stmt) []string {
	if both, ok := stmt.Cmd.(*syntax.BinaryCmd); ok {
		left, right := writersOf(both.X), writersOf(both.Y)
		if both.Op != syntax.Pipe && both.Op != syntax.PipeAll {
			return append(left, right...)
		}
		if onlyFilters(right) {
			return left
		}
		return right
	}
	var names []string
	syntax.Walk(stmt, func(node syntax.Node) bool {
		if call, ok := node.(*syntax.CallExpr); ok && len(call.Args) > 0 {
			names = append(names, programOf(call))
		}
		return true
	})
	return names
}

func onlyFilters(names []string) bool {
	return !slices.ContainsFunc(names, func(name string) bool { return !slices.Contains(filters, name) })
}

// programOf returns the program that call runs, behind launchers such as sudo.
func programOf(call *syntax.CallExpr) string {
	for _, arg := range call.Args {
		text := wordText(arg)
		if text == "" {
			return "" // a variable: only the shell knows
		}
		word := path.Base(text)
		isArgument := strings.HasPrefix(word, "-") || strings.Contains(word, "=") || launcherArgument.MatchString(word)
		if !slices.Contains(launchers, word) && !isArgument {
			return word
		}
	}
	return ""
}
