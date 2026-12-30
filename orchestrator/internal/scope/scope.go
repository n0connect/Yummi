// Package scope extracts the network target from a tool command string.
//
// It is the single source of truth shared by every component that needs to know
// "what host is this command going to talk to": the conductor (proposal
// validation), the executor (pre-exec gateway scope check), and the API's direct
// exec endpoint. Keeping one implementation means the validator and the executor
// always reason about the *same* target — a divergence here would let a command
// be scope-checked against one host but actually unlocked for another.
package scope

import (
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// hostnamePattern matches a syntactically valid DNS hostname as a WHOLE token.
var hostnamePattern = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?)*\.[a-zA-Z]{2,}$`)

func validTarget(tok string) string {
	if addr, err := netip.ParseAddr(tok); err == nil {
		return addr.String()
	}
	if pfx, err := netip.ParsePrefix(tok); err == nil {
		return pfx.String()
	}
	if hostnamePattern.MatchString(tok) {
		return tok
	}
	if host, port, err := net.SplitHostPort(tok); err == nil && port != "" {
		if p, err := strconv.Atoi(port); err == nil && p > 0 && p <= 65535 {
			if addr, err := netip.ParseAddr(host); err == nil {
				return addr.String()
			}
			if hostnamePattern.MatchString(host) {
				return host
			}
		}
	}
	return ""
}

// ExtractTargets returns every distinct IP, CIDR, or hostname a command
// appears to target, in argument order. An empty slice means none can be
// identified.
//
// Commands are parsed with mvdan.cc/sh/v3 (Bash mode) so chained commands,
// subshells, quoted values, and heredoc bodies are all inspected. If a partial
// or syntactically invalid snippet cannot be parsed, it falls back to token
// scanning so fail-closed extraction never degrades.
func ExtractTargets(command string) []string {
	var targets []string
	eachArgument(command, func(tok string) {
		if target := extractTokenTarget(tok); target != "" && !slices.Contains(targets, target) {
			targets = append(targets, target)
		}
	})
	return targets
}

// eachArgument visits every word of command that can name a target: the arguments
// of each program in it, those of a nested shell, and heredoc bodies.
func eachArgument(command string, visit func(tok string)) {
	file, err := parse(command)
	if err != nil {
		scanTokens(command, true, visit)
		return
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.CallExpr:
			for i, arg := range n.Args {
				if i == 0 {
					continue // command name / binary path
				}
				text := wordText(arg)
				visit(text)
				// Also inspect nested commands passed via bash -c '...'
				if isNestedShellArg(n.Args, i) {
					eachArgument(text, visit)
				}
			}
		case *syntax.Redirect:
			if n.Hdoc != nil {
				scanTokens(wordText(n.Hdoc), false, visit)
			}
		}
		return true
	})
}

func parse(command string) (*syntax.File, error) {
	return syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
}

// ExtractTarget preserves the single-target API for callers that only need a
// representative target. Enforcement paths must use ExtractTargets.
func ExtractTarget(command string) string {
	targets := ExtractTargets(command)
	if len(targets) == 0 {
		return ""
	}
	return targets[0]
}

func isNestedShellArg(args []*syntax.Word, idx int) bool {
	if idx < 2 || len(args) <= idx {
		return false
	}
	prev := wordText(args[idx-1])
	return prev == "-c" || prev == "-lc" || prev == "-ic"
}

func wordText(w *syntax.Word) string {
	if w == nil {
		return ""
	}
	var b strings.Builder
	for _, part := range w.Parts {
		appendPart(&b, part)
	}
	return b.String()
}

func appendPart(b *strings.Builder, part syntax.WordPart) {
	switch p := part.(type) {
	case *syntax.Lit:
		b.WriteString(p.Value)
	case *syntax.SglQuoted:
		b.WriteString(p.Value)
	case *syntax.DblQuoted:
		for _, inner := range p.Parts {
			appendPart(b, inner)
		}
	}
}

func scanTokens(text string, skipFirst bool, addToken func(string)) {
	for i, tok := range strings.Fields(text) {
		if skipFirst && i == 0 {
			continue
		}
		addToken(tok)
	}
}

func extractTokenTarget(tok string) string {
	if strings.HasPrefix(tok, "-") {
		eq := strings.IndexByte(tok, '=')
		if eq < 0 {
			return ""
		}
		tok = tok[eq+1:]
	}
	tok = strings.Trim(tok, "\"'")
	if tok == "" {
		return ""
	}
	if strings.HasPrefix(tok, "/") || strings.HasPrefix(tok, "./") || strings.HasPrefix(tok, "../") {
		return ""
	}
	if strings.Contains(tok, "://") {
		if u, err := url.Parse(tok); err == nil {
			return validTarget(u.Hostname())
		}
		return ""
	}
	return validTarget(tok)
}
