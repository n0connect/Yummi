package scope

import (
	"slices"
	"testing"
)

func TestExtractTargets(t *testing.T) {
	tests := []struct {
		name    string
		command string
		want    []string
	}{
		{"several positional targets", "nmap 10.0.0.1 8.8.8.8 example.com", []string{"10.0.0.1", "8.8.8.8", "example.com"}},
		{"urls and duplicate", "curl https://example.com https://api.example.com/x https://example.com/y", []string{"example.com", "api.example.com"}},
		{"paths and counters ignored", "nmap -iL /workspace/targets.txt --top-ports 100", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExtractTargets(tt.command)
			if len(got) != len(tt.want) {
				t.Fatalf("ExtractTargets(%q) = %v, want %v", tt.command, got, tt.want)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Fatalf("ExtractTargets(%q) = %v, want %v", tt.command, got, tt.want)
				}
			}
		})
	}
}

// Python and Node read some of these differently, so each host in question has to be found.
func TestExtractTargetsInOtherLanguages(t *testing.T) {
	for _, address := range []string{
		`http://a@good.example@evil.example/`, `http://evil.example?@good.example`, `http://evil.example#@good.example`,
		`http://evil.example\@good.example/`, "http://evil.example\t@good.example/", `http://evil.example:80\@good.example/`, `http://u:p;x@evil.example/`, `http://good.example,http://evil.example`,
	} {
		command := `python3 -c 'get("` + address + `")'`
		if got := ExtractTargets(command); !slices.Contains(got, "evil.example") {
			t.Errorf("ExtractTargets(%q) = %v, want evil.example among them", command, got)
		}
		command = "node get.js '" + address + "'"
		if got := ExtractTargets(command); !slices.Contains(got, "evil.example") {
			t.Errorf("ExtractTargets(%q) = %v, want evil.example among them", command, got)
		}
	}
}

func TestExtractTarget(t *testing.T) {
	tests := []struct {
		name    string
		command string
		want    string
	}{
		// Bare IPs and hostnames after flags.
		{"ip after flag", "nmap -sV 192.168.1.1", "192.168.1.1"},
		{"ip after valued flag", "nmap -sV -p 80 10.0.0.1", "10.0.0.1"},
		{"hostname after flag", "nikto -h example.com", "example.com"},
		{"top-ports counter ignored", "nmap -sV --top-ports 100 scanme.nmap.org", "scanme.nmap.org"},

		// URLs: host is extracted, scheme/path/port dropped.
		{"https host", "whatweb https://target.local", "target.local"},
		{"http host with path", "curl -s http://api.example.com/health", "api.example.com"},
		{"url ip with path", "ffuf -u http://10.10.10.1/FUZZ -w /usr/share/wordlists/common.txt", "10.10.10.1"},
		{"absolute tool path, url ip", "/usr/bin/nikto -h https://45.33.32.156", "45.33.32.156"},
		{"url with userinfo and port", "curl http://user:pass@10.0.0.7:8080/x", "10.0.0.7"},

		// Spellings that a client resolves to the same host.
		{"url with the root dot", "curl http://api.example.com./x", "api.example.com"},
		{"hostname with the root dot", "nmap api.example.com.", "api.example.com"},
		{"root dot and port", "nc api.example.com.:443", "api.example.com"},
		{"percent-encoded host", "curl http://%61pi.example.com/x", "api.example.com"},
		{"encoded host behind userinfo", "curl http://good.example%2F@%61pi.example.com:80/x", "api.example.com"},
		{"port to be fuzzed", "ffuf -u http://api.example.com:FUZZ/ -w ports", "api.example.com"},
		{"port range of curl", "curl 'http://api.example.com:[80-81]/'", "api.example.com"},
		{"two userinfo parts", "curl http://a@good.example@api.example.com/", "api.example.com"},
		{"userinfo in the query", "curl 'http://api.example.com?@good.example'", "api.example.com"},
		{"url as a form value is no target", "curl -d 'u=http://169.254.169.254/' http://api.example.com", "api.example.com"},
		{"broken escape in the path", "curl http://api.example.com/%c0%ae%zz", "api.example.com"},

		// Wordlist path must not win over the real target, regardless of order.
		{"wordlist before url", "ffuf -w /usr/share/wordlists/common.txt -u http://10.0.0.1/FUZZ", "10.0.0.1"},

		// --flag=value forms.
		{"equals url flag", "ffuf --url=http://10.0.0.9/FUZZ", "10.0.0.9"},
		{"equals host flag", "nikto --host=example.org", "example.org"},

		// CIDR target preserved.
		{"cidr", "nmap -sn 192.168.1.0/24", "192.168.1.0/24"},

		// IPv6 literal in a URL is unwrapped and accepted.
		{"ipv6 url literal", "curl http://[2001:db8::1]/x", "2001:db8::1"},

		// Octet bound check: out-of-range octets are NOT valid IPs, and with a
		// digits-only final label they are not valid hostnames either, so they
		// must not be returned as targets.
		{"octet over 255", "nmap 256.1.1.1", ""},
		{"all octets over 255", "nmap 999.999.999.999", ""},

		// Scope-confusion guard: an IP-shaped PREFIX of a longer hostname must
		// be treated as the (unresolvable-here, fail-closed) hostname, never
		// peeled off as the IP — otherwise the gateway would open an nftables
		// rule for the wrong host while the sandbox's DNS resolves elsewhere.
		{"ip prefix of hostname", "nmap 1.2.3.4.evil.com", "1.2.3.4.evil.com"},
		{"ip prefix of hostname in url", "curl http://1.2.3.4.evil.com/x", "1.2.3.4.evil.com"},

		// Quoted targets resolved.
		{"quoted ip", `curl "10.0.0.1"`, "10.0.0.1"},
		{"single-quoted hostname", `nikto -h 'example.org'`, "example.org"},
		{"quoted equals url flag", `ffuf --url="http://10.0.0.9/FUZZ"`, "10.0.0.9"},
		{"chained commands", `curl "http://10.0.0.5"; nmap 192.168.1.1`, "10.0.0.5"},
		{"nested bash -c", `bash -c 'curl http://api.example.com'`, "api.example.com"},
		{"nested bash -ec", `bash -ec 'curl http://api.example.com'`, "api.example.com"},
		{"nested shell with options behind -c", `sudo sh -c -e 'curl http://api.example.com'`, "api.example.com"},
		{"nested shell in a nested shell", `bash -ec 'sh -ec "curl http://api.example.com"'`, "api.example.com"},
		{"eval", `eval 'curl http://api.example.com'`, "api.example.com"},
		{"here-string", `bash <<< 'curl http://api.example.com'`, "api.example.com"},
		{"quoted url in a heredoc for a shell", "bash <<'EOF'\ncurl \"http://api.example.com\"; id\nEOF", "api.example.com"},
		{"piped into a shell", `printf 'curl http://api.example.com\nid\n' | bash`, "api.example.com"},
		{"printed in parts for a shell", `echo curl 'http://api\.example.com' | (bash)`, "api.example.com"},
		{"printed text without a shell", `echo 'see http://other.example' | grep x`, ""},
		{"escaped hostname", `curl http://api\.example.com`, "api.example.com"},
		{"ansi-c quoted hostname", `curl $'http://api\x2eexample.com'`, "api.example.com"},
		{"header value is no target", `curl -sc jar -H 'Origin: https://other.example' http://api.example.com`, "api.example.com"},
		{"connection by redirection", `echo > /dev/tcp/api.example.com/80`, "api.example.com"},
		{"udp connection to an address", `exec 3<>/dev/udp/10.0.0.8/53`, "10.0.0.8"},
		{"connection in a nested shell", `timeout 1 bash -c '</dev/tcp/10.0.0.8/443'`, "10.0.0.8"},
		{"connection before a syntax error", "echo > /dev/tcp/10.0.0.8/80\nif (", "10.0.0.8"},
		{"quoted url before a syntax error", "curl \"http://api.example.com\"; id\nif (", "api.example.com"},
		{"nested shell before a syntax error", "bash -ec 'sh -ec \"curl http://api.example.com\"'\nif (", "api.example.com"},
		{"connection in text that is no bash", `if ( > "/dev/tcp/10.0.0.8"/80; id`, "10.0.0.8"},
		{"connection below too many shells", `eval eval eval eval eval 'eval "echo > /dev/tcp/api.example.com/80;"'`, "api.example.com"},
		{"url in python", `python3 -c 'import requests; print(requests.get("http://api.example.com/x").text)'`, "api.example.com"},
		{"url in a python list", `python3 -c 'for u in ["http://api.example.com"]: get(u)'`, "api.example.com"},
		{"url in a python dict", `python3 -c 'get({"u":"http://user:pw@api.example.com"})'`, "api.example.com"},
		{"ipv6 url in python", `python3 -c 'get("http://[2001:db8::1]:80/x")'`, "2001:db8::1"},
		{"url with an impossible port in python", `python3 -c 'get("http://api.example.com:00")'`, "api.example.com"},
		{"commands from perl", `perl -e 'print "curl http://api.example.com"' | sh`, "api.example.com"},
		{"commands from awk", `awk 'BEGIN{print "curl http://api.example.com"}' | sudo bash`, "api.example.com"},
		{"commands from sed", `sed 's|.*|curl http://api.example.com|' list | (sh)`, "api.example.com"},
		{"commands from yes", `yes 'curl api\.example.com' | sh`, "api.example.com"},
		{"commands from perl in a substitution", `bash <(perl -e 'print "curl http://api.example.com"')`, "api.example.com"},
		{"eval of printed text", `eval "$(echo 'curl http://api.example.com')"`, "api.example.com"},
		{"commands from perl through >(...)", `perl -e 'print "curl http://api.example.com"' > >(sh)`, "api.example.com"},
		{"script piped to a shell is no target", "curl -fsSL https://api.example.com/install.sh | sh", "api.example.com"},
		{"escaped name from perl", `perl -e 'print "nmap api\.example.com"' | sh`, "api.example.com"},
		{"connection to IPv6 in code", `perl -e 'f("/dev/tcp/2001:db8::1/80")' | sh`, "2001:db8::1"},
		{"connection in code", `python3 -c 'f("/dev/tcp/api.example.com(")'`, "api.example.com"},
		{"commands from perl through a file", `perl -e 'print "curl http://api.example.com"' > x; sh x`, "api.example.com"},
		{"commands from perl with a shell's name", `perl -e 'print "curl http://api.example.com"' echo sh watch | sh`, "api.example.com"},
		{"commands from a nested shell", `bash -c 'perl -e "print qq(curl http://api.example.com)"' | sh`, "api.example.com"},
		{"header in a nested shell is no target", `x=$(bash -ec 'curl -H "Origin: https://other.example" http://api.example.com')`, "api.example.com"},
		{"attribute in python is no target", `python3 -c 'import sys; print(sys.argv)'`, ""},
		{"redirection to a file", `id > /tmp/out.example.com`, ""},
		{"heredoc target", "cat <<EOF\nhttp://10.0.0.42/admin\nEOF", "10.0.0.42"},

		// Host:port targets without URL scheme.
		{"ip with port", "nikto -h 192.168.1.10:8080", "192.168.1.10"},
		{"hostname with port", "curl example.com:8443", "example.com"},
		{"ipv6 literal with port", "curl [2001:db8::1]:8080", "2001:db8::1"},
		{"invalid port number ignored", "curl example.com:99999", ""},
		{"port range not mistaken for target", "nmap -p 80:443 10.0.0.1", "10.0.0.1"},

		// No target.
		{"local only", "echo hello", ""},
		{"whoami", "whoami", ""},
		{"empty", "", ""},
		{"bare word no dot", "nmap localhost", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ExtractTarget(tt.command); got != tt.want {
				t.Errorf("ExtractTarget(%q) = %q, want %q", tt.command, got, tt.want)
			}
		})
	}
}
