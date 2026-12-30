package scope

import (
	"net/netip"
	"path"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/publicsuffix"
)

// fileSuffixes end the names of files that would pass for a hostname. Some are also
// top-level domains; such a host counts when it stands in a URL.
var fileSuffixes = []string{
	".conf", ".csv", ".gnmap", ".html", ".js", ".json", ".jsonl", ".log", ".lst", ".md", ".nmap", ".out",
	".pcap", ".php", ".pl", ".ps1", ".py", ".rb", ".rs", ".sh", ".so", ".txt", ".xml", ".yaml", ".yml", ".zip",
}

var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

// Hosts returns the single hosts that command names, in lower case and in argument
// order. ExtractTargets guards the network, so it misses nothing and also returns
// networks and words that only look like a hostname. What is stored has to be right
// instead: a bare name counts only when no address and no URL is given.
func Hosts(command string) []string {
	var found hostList
	eachArgument(command, found.add)
	return found.best()
}

// HostsInText is Hosts for prose and tool output.
func HostsInText(text string) []string {
	var found hostList
	for _, tok := range strings.FieldsFunc(text, endsHost) {
		found.add(strings.TrimRight(tok, ".:"))
	}
	return found.best()
}

// MentionsOnly reports whether text names no other machine than host. What it lets
// through may be shown to someone else, so unlike HostsInText it takes every dotted
// word, network and odd notation for another machine, and spares only versions and
// files. A name without a dot, such as "dc01", looks like any word and goes unnoticed.
func MentionsOnly(text, host string) bool {
	if strings.Contains(text, `\\`) {
		return false // a Windows share
	}
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(".:-_", r)
	})
	return !slices.ContainsFunc(words, func(word string) bool { return namesOther(word, host) })
}

// macColons is how many colons a hardware address has. Only IPv6 has more.
const macColons = 5

func namesOther(word, host string) bool {
	if addr, err := netip.ParseAddr(strings.Trim(word, ".")); err == nil {
		return addr.Unmap().String() != host
	}
	if strings.Contains(word, "::") || strings.Count(word, ":") > macColons {
		return true // an IPv6 address with something attached
	}
	return slices.ContainsFunc(strings.Split(word, ":"), func(part string) bool {
		part = strings.Trim(part, ".-_")
		if addr, err := netip.ParseAddr(part); err == nil {
			return addr.Unmap().String() != host
		}
		return part != host && strings.Contains(part, ".") && !isVersion(part) && !isFile(part)
	})
}

// isVersion reports whether a dotted word is a version. No top-level domain starts
// with a digit, and an address has four parts.
func isVersion(word string) bool {
	last := word[strings.LastIndexByte(word, '.')+1:]
	return strings.Count(word, ".") < 3 && last[0] >= '0' && last[0] <= '9'
}

// isFile reports whether a dotted word can only be the name of a file.
func isFile(word string) bool {
	_, isDomain := publicsuffix.PublicSuffix(word)
	return !isDomain && slices.Contains(fileSuffixes, path.Ext(word))
}

// Host returns the host that s names as an address, a name or a URL, or "" when it
// names none or a whole network.
func Host(s string) string {
	host, _ := hostOf(strings.TrimSpace(s))
	return host
}

// Global reports whether host is the same machine for everybody. A private address,
// or a name outside the public suffix list, belongs to another one in every engagement.
func Global(host string) bool {
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		return addr.IsGlobalUnicast() && !addr.IsPrivate() && !carrierNAT.Contains(addr)
	}
	suffix, icann := publicsuffix.PublicSuffix(host)
	listed := icann || strings.Contains(suffix, ".") // the rest falls under the default rule
	return Host(host) != "" && host != suffix && listed && suffix != "home.arpa"
}

// hostList collects hosts, those that are certain apart from those that may be a file.
type hostList struct{ certain, likely []string }

func (l *hostList) add(tok string) {
	host, certain := hostOf(tok)
	into := &l.likely
	if certain {
		into = &l.certain
	}
	if host != "" && !slices.Contains(*into, host) {
		*into = append(*into, host)
	}
}

func (l *hostList) best() []string {
	if len(l.certain) > 0 {
		return l.certain
	}
	return l.likely
}

// hostOf returns the host in one word. An address or a URL is certain to name one.
func hostOf(tok string) (host string, certain bool) {
	isURL := strings.Contains(tok, "://")
	if !isURL {
		tok = tok[strings.LastIndexByte(tok, '@')+1:] // user@host
		if _, err := netip.ParsePrefix(tok); err != nil && !strings.HasPrefix(tok, "/") {
			tok, _, _ = strings.Cut(tok, "/") // host/path
		}
	}
	host = strings.ToLower(extractTokenTarget(tok))
	if strings.Contains(host, "/") {
		return "", false // a network
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Unmap().String(), true
	}
	if !isURL && slices.Contains(fileSuffixes, path.Ext(host)) {
		return "", false
	}
	return host, isURL
}

// endsHost reports whether r stands between two words of a text.
func endsHost(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("\"'`()[]{}<>|,;=", r)
}
