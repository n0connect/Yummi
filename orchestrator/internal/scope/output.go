package scope

import (
	"slices"

	"mvdan.cc/sh/v3/syntax"

	"github.com/n0connect/yummi/orchestrator/internal/shellcmd"
)

// Programs that do not decide what a command prints.
var (
	// filters pass on a part of what is piped into them.
	filters = []string{"awk", "column", "cut", "egrep", "grep", "head", "sed", "sort", "tail", "tee", "tr", "uniq"}
	// quiet programs print nothing, or only what the caller wrote.
	quiet = []string{"cd", "echo", "export", "mkdir", "printf", "set", "sleep", "touch", "true"}
)

// OutputProgram returns the one program whose output command shows: nmap for
// "nmap -sV host | tee scan.txt". It is "" when several programs write it or when
// that cannot be told, so a caller may trust the format but never the content.
func OutputProgram(command string) string {
	file, err := shellcmd.Parse(command)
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
			names = append(names, shellcmd.Program(call))
		}
		return true
	})
	return names
}

func onlyFilters(names []string) bool {
	return !slices.ContainsFunc(names, func(name string) bool { return !slices.Contains(filters, name) })
}
