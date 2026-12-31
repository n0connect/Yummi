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

	"github.com/n0connect/yummi/orchestrator/internal/shellcmd"
)

// hostnamePattern matches a syntactically valid DNS hostname as a WHOLE token.
var hostnamePattern = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?)*\.[a-zA-Z]{2,}$`)

var (
	// addressPattern finds the host of a URL, or of a file such as /dev/tcp/host/80,
	// inside other text.
	addressPattern = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://(?:[^\s/@"']*@)?(?:\[([0-9a-fA-F:.]+)\]|([a-zA-Z0-9.-]+))` +
		`|/dev/(?:tcp|udp)/([a-zA-Z0-9.:-]+)`)
	// shellMarks takes out the quotes and escapes that can stand inside an address.
	shellMarks = strings.NewReplacer(`"`, "", "'", "", `\`, "")
)

func validTarget(tok string) string {
	tok = strings.TrimSuffix(tok, ".") // the root, as in example.com.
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
			if host = strings.TrimSuffix(host, "."); hostnamePattern.MatchString(host) {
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
// Package shellcmd reads the command, so chained commands, subshells, quoted values,
// nested shells, and heredoc bodies are all inspected. Text that is not valid Bash to
// its end is also searched for tokens and addresses, so fail-closed extraction never
// degrades. A target that exists only while the command runs, such
// as the value of a variable, is not found; the gateway's packet filter decides then.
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
// of each program in it, those of a nested shell, here-documents, and the hosts of
// redirections to /dev/tcp and /dev/udp.
func eachArgument(command string, visit func(tok string)) {
	shellcmd.Walk(command, func(node syntax.Node) {
		switch n := node.(type) {
		case *syntax.CallExpr:
			for i, word := range shellcmd.Words(n) {
				if i > 0 { // the first one is the program
					visit(word)
				}
			}
		case *syntax.Redirect:
			scanTokens(shellcmd.HereText(n), false, visit)
			if host, ok := shellcmd.NetworkHost(shellcmd.Text(n.Word)); ok {
				visit(host)
			}
		}
	}, func(text string) {
		scanTokens(text, true, visit)
		// A quote can end an address, or stand inside it.
		for _, form := range []string{text, shellMarks.Replace(text)} {
			for _, match := range addressPattern.FindAllStringSubmatch(form, -1) {
				visit(strings.TrimRight(strings.Join(match[1:], ""), ".-")) // one of them holds the host
			}
		}
	})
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

func scanTokens(text string, skipFirst bool, addToken func(string)) {
	for i, tok := range strings.Fields(text) {
		if skipFirst && i == 0 {
			continue
		}
		addToken(tok)
	}
}

// urlHost returns the host of a URL. Clients send what url.Parse refuses, such as a
// broken escape in the path, and decode a host like %65xample.com.
func urlHost(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Hostname()
	}
	scheme, rest, _ := strings.Cut(raw, "://")
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		rest = rest[:end]
	}
	host, err := url.PathUnescape(rest[strings.LastIndexByte(rest, '@')+1:])
	if err != nil {
		return ""
	}
	u, err := url.Parse(scheme + "://" + host)
	if err != nil {
		return ""
	}
	return u.Hostname()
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
		return validTarget(urlHost(tok))
	}
	return validTarget(tok)
}
