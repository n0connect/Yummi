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
	"unicode"

	"mvdan.cc/sh/v3/syntax"

	"github.com/n0connect/yummi/orchestrator/internal/shellcmd"
)

// hostnamePattern matches a syntactically valid DNS hostname as a WHOLE token.
var hostnamePattern = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?)*\.[a-zA-Z]{2,}$`)

var (
	urlScheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*$`)
	// connectionFile finds the host of a file such as /dev/tcp/host/80 inside other text.
	connectionFile = regexp.MustCompile(`/dev/(?:tcp|udp)/([^\s/"']+)`)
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
	add := func(tok string) {
		if target := extractTokenTarget(tok); target != "" && !slices.Contains(targets, target) {
			targets = append(targets, target)
		}
	}
	eachArgument(command, func(tok string) {
		add(tok)
		if value := argumentValue(tok); isURL(value) && URLHost(value) == "" {
			visitAddresses(value, add) // each client may choose another name in it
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
			searchText(shellcmd.HereText(n), false, visit)
			if host, ok := shellcmd.NetworkHost(shellcmd.Text(n.Word)); ok {
				visit(host)
			}
		}
	}, func(text string, nextToShell bool) {
		searchText(text, true, visit)
		// Code is full of names such as args.output, so a bare name counts only where a
		// shell may run what the code writes.
		if nextToShell {
			_, joined := shellcmd.Plain(text)
			visitNames(text, visit)
			visitNames(joined, visit)
		}
	})
}

// searchText visits the words, URLs and connections in a text of any language. A quote
// can end an address, or stand inside it.
func searchText(text string, skipFirst bool, visit func(tok string)) {
	_, joined := shellcmd.Plain(text)
	scanTokens(text, skipFirst, visit)
	visitAddresses(text, visit)
	visitAddresses(joined, visit)
}

// visitAddresses visits the hosts of all URLs and connections in a text of any language.
// Clients disagree about the host of http://a@b\@c, so every name in its place counts.
func visitAddresses(text string, visit func(tok string)) {
	for _, match := range connectionFile.FindAllStringSubmatch(text, -1) {
		visit(match[1]) // whole, for an IPv6 address
		visitNames(match[1], visit)
	}
	for _, rest := range strings.Split(text, "://")[1:] {
		authority := untilAny(rest, "/?#\"' \t\r\n")
		visit(authorityHost(authority))
		visitNames(authority, visit)
	}
}

// visitNames visits what other punctuation separates. A slash stays in, because the last
// part of a path such as example.com/install.sh is no host.
func visitNames(text string, visit func(tok string)) {
	for _, name := range strings.FieldsFunc(text, endsName) {
		visit(strings.TrimRight(name, "/"))
	}
}

func endsName(r rune) bool {
	return !strings.ContainsRune("./-", r) && !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

func untilAny(s, ends string) string {
	if end := strings.IndexAny(s, ends); end >= 0 {
		return s[:end]
	}
	return s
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

// URLHost returns the host of a URL. It goes by the authority alone: clients also send
// what url.Parse refuses, such as http://host:FUZZ/ or a broken escape in the path, and
// decode a host like %65xample.com. It is "" when raw is no URL, and when clients
// disagree: for http://a\@b a browser connects to a, and curl to b.
func URLHost(raw string) string {
	if !isURL(raw) {
		return ""
	}
	_, rest, _ := strings.Cut(raw, "://")
	return authorityHost(untilAny(rest, "/?#"))
}

func isURL(raw string) bool {
	scheme, _, found := strings.Cut(raw, "://")
	return found && urlScheme.MatchString(scheme)
}

func authorityHost(authority string) string {
	if strings.ContainsFunc(authority, isDisputed) {
		return ""
	}
	host := authority[strings.LastIndexByte(authority, '@')+1:]
	if inner, isIPv6 := strings.CutPrefix(host, "["); isIPv6 {
		return untilAny(inner, "]")
	}
	decoded, err := url.PathUnescape(untilAny(host, ":"))
	if err != nil || strings.ContainsFunc(decoded, func(r rune) bool { return endsName(r) && r != '_' || r == '/' }) {
		return "" // no host name for any client
	}
	return decoded
}

// isDisputed reports the characters in an authority that some clients take for its end
// or leave out, and others do not.
func isDisputed(r rune) bool {
	return r == '\\' || unicode.IsSpace(r) || unicode.IsControl(r)
}

// argumentValue returns the part of an argument that can name a target, or "": the value
// of --option=value, and no option or path.
func argumentValue(tok string) string {
	if strings.HasPrefix(tok, "-") {
		_, tok, _ = strings.Cut(tok, "=")
	}
	tok = strings.Trim(tok, "\"'")
	if strings.HasPrefix(tok, "/") || strings.HasPrefix(tok, "./") || strings.HasPrefix(tok, "../") {
		return ""
	}
	return tok
}

func extractTokenTarget(tok string) string {
	value := argumentValue(tok)
	if strings.Contains(value, "://") {
		return validTarget(URLHost(value))
	}
	return validTarget(value)
}
