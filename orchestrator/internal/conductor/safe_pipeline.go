package conductor

import (
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// safeLocalBinaries is the set of programs a chained pipeline's segments may
// invoke to qualify for isSafeLocalPipeline's floor below. Deliberately
// excludes anything that can itself execute arbitrary code via its own
// arguments (awk, sed, find, xargs, env, eval, shells, interpreters).
var safeLocalBinaries = map[string]bool{
	"cat": true, "sort": true, "uniq": true, "grep": true, "egrep": true, "fgrep": true,
	"rg": true, "wc": true, "head": true, "tail": true, "echo": true, "cut": true,
	"tr": true, "jq": true, "tee": true, "basename": true, "dirname": true,
	"mkdir": true, "touch": true, "ls": true, "pwd": true, "cd": true, "which": true,
	"true": true, "false": true, "date": true, "stat": true, "file": true,
	"md5sum": true, "sha1sum": true, "sha256sum": true,
	"ip": true, "ss": true, "ps": true, "who": true, "w": true, "uname": true,
	"hostname": true, "arp": true, "netstat": true, "ifconfig": true, "route": true,
	"id": true, "whoami": true, "uptime": true, "df": true, "free": true,
	"lsof": true, "getent": true, "nproc": true,
}

func isSafeLocalPipeline(cmd string) bool {
	commands, ok := plainCommands(cmd)
	if !ok || len(commands) < 2 {
		return false
	}
	for _, c := range commands {
		if len(c.words) == 0 || !safeLocalBinaries[c.words[0]] || startsProgram(c) {
			return false
		}
	}
	return true
}

var programOptions = map[string][]string{
	"rg":   {"--pre", "--hostname-bin"},
	"sort": {"--co"},
}

func startsProgram(c plainCommand) bool {
	name, args := c.words[0], c.words[1:]
	if name == "ip" {
		return !ipOnlyShows(args)
	}
	if name == "tee" {
		for _, arg := range args {
			if strings.HasPrefix(arg, "-") {
				continue
			}
			if isSensitiveWriteTarget(arg) {
				return true
			}
		}
		return false
	}
	options, risky := programOptions[name]
	if !risky {
		return false
	}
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

func ipOnlyShows(args []string) bool {
	for len(args) > 0 && slices.Contains(ipDisplayOptions, args[0]) {
		args = args[1:]
	}
	if len(args) == 0 || !slices.Contains(ipObjects, args[0]) {
		return false
	}
	return len(args) == 1 || slices.Contains(ipReadVerbs, args[1])
}

type plainCommand struct {
	words      []string
	optionGlob bool
}

var networkFiles = []string{"/dev/tcp/", "/dev/udp/"}

// plainCommands parses line with mvdan.cc/sh/v3 (Bash mode) and accepts only
// chains of simple CallExpr commands connected by ;, newline, |, &&, or ||.
// Anything else (comments, background &, subshells, braces, loops, functions,
// expansions, escapes, heredocs, network redirections) is rejected.
func plainCommands(line string) ([]plainCommand, bool) {
	if strings.ContainsRune(line, '\r') {
		return nil, false
	}
	parser := syntax.NewParser(syntax.Variant(syntax.LangBash), syntax.KeepComments(true))
	file, err := parser.Parse(strings.NewReader(line), "")
	if err != nil || len(file.Stmts) == 0 {
		return nil, false
	}
	var out []plainCommand
	for _, stmt := range file.Stmts {
		if !collectPlainStmt(stmt, &out) {
			return nil, false
		}
	}
	return out, true
}

func collectPlainStmt(stmt *syntax.Stmt, out *[]plainCommand) bool {
	if stmt == nil || stmt.Negated || stmt.Background || stmt.Coprocess || len(stmt.Comments) > 0 {
		return false
	}
	if !collectPlainRedirects(stmt.Redirs) {
		return false
	}
	switch cmd := stmt.Cmd.(type) {
	case *syntax.CallExpr:
		if len(cmd.Assigns) > 0 || len(cmd.Args) == 0 {
			return false
		}
		var pc plainCommand
		for _, w := range cmd.Args {
			text, optGlob, ok := plainWord(w)
			if !ok {
				return false
			}
			if optGlob {
				pc.optionGlob = true
			}
			pc.words = append(pc.words, text)
		}
		*out = append(*out, pc)
		return true
	case *syntax.BinaryCmd:
		if cmd.Op != syntax.Pipe && cmd.Op != syntax.AndStmt && cmd.Op != syntax.OrStmt {
			return false
		}
		if len(stmt.Redirs) > 0 {
			return false
		}
		return collectPlainStmt(cmd.X, out) && collectPlainStmt(cmd.Y, out)
	default:
		return false
	}
}

func collectPlainRedirects(redirs []*syntax.Redirect) bool {
	for _, r := range redirs {
		if r.Op != syntax.RdrOut && r.Op != syntax.AppOut && r.Op != syntax.RdrIn {
			return false
		}
		if r.Hdoc != nil || r.Word == nil {
			return false
		}
		target, _, ok := plainWord(r.Word)
		if !ok {
			return false
		}
		if slices.ContainsFunc(networkFiles, func(prefix string) bool {
			return strings.HasPrefix(target, prefix)
		}) {
			return false
		}
		// Write/append redirections to dotfiles (~/.bashrc, .ssh/authorized_keys),
		// parent traversals, or system directories must not qualify for the
		// safe-local-pipeline floor.
		if (r.Op == syntax.RdrOut || r.Op == syntax.AppOut) && isSensitiveWriteTarget(target) {
			return false
		}
	}
	return true
}

// isSensitiveWriteTarget rejects paths that touch dotfiles/hidden directories
// (such as ~/.bashrc, ~/.profile, ~/.ssh/authorized_keys), parent traversals,
// or system/root paths, while keeping ordinary workspace/relative output files
// (out.txt, counts.txt, /tmp/..., /dev/null) allowed in safe local pipelines.
func isSensitiveWriteTarget(target string) bool {
	if target == "/dev/null" {
		return false
	}
	t := strings.TrimSpace(target)
	if t == "" {
		return true
	}
	for _, prefix := range []string{"/etc/", "/usr/", "/bin/", "/sbin/", "/root/", "/var/", "/boot/", "/lib/", "/proc/", "/sys/", "/dev/"} {
		if strings.HasPrefix(t, prefix) {
			return true
		}
	}
	for _, seg := range strings.Split(t, "/") {
		if seg == ".." {
			return true
		}
		if len(seg) > 1 && seg[0] == '.' {
			return true
		}
	}
	return false
}

func plainWord(w *syntax.Word) (text string, optionGlob, ok bool) {
	if w == nil || len(w.Parts) == 0 {
		return "", false, false
	}
	var b strings.Builder
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			if strings.ContainsAny(p.Value, "\\{}") {
				return "", false, false
			}
			full := b.String() + p.Value
			if idx := strings.IndexAny(full, "*?["); idx >= 0 {
				prefix := full[:idx]
				if prefix == "" || strings.HasPrefix(prefix, "-") {
					optionGlob = true
				}
			}
			b.WriteString(p.Value)
		case *syntax.SglQuoted:
			if p.Dollar {
				return "", false, false
			}
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			if p.Dollar {
				return "", false, false
			}
			for _, inner := range p.Parts {
				lit, isLit := inner.(*syntax.Lit)
				if !isLit || hasActiveDoubleQuoteEscape(lit.Value) {
					return "", false, false
				}
				b.WriteString(lit.Value)
			}
		default:
			return "", false, false
		}
	}
	return b.String(), optionGlob, true
}

func hasActiveDoubleQuoteEscape(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			continue
		}
		if i+1 >= len(s) || strings.ContainsRune("\\$`\"\n", rune(s[i+1])) {
			return true
		}
	}
	return false
}
