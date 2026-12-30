package scope

import (
	"slices"
	"testing"
)

func TestHosts(t *testing.T) {
	tests := []struct {
		command string
		want    []string
	}{
		{"nmap -sV 10.0.0.5", []string{"10.0.0.5"}},
		{"nmap -sV 10.0.0.0/24", nil},
		{"curl -o page.html http://10.0.0.5:8080/login", []string{"10.0.0.5"}},
		{"nmap -oN scan.txt Shop.Acme.com", []string{"shop.acme.com"}},
		{"httpx -l subdomains.txt", nil},
		{"ssh root@10.0.0.9 id", []string{"10.0.0.9"}},
		{"curl http://10.0.0.5/ && curl http://10.0.0.9/", []string{"10.0.0.5", "10.0.0.9"}},
		{`bash -c "curl http://shop.acme.com/"`, []string{"shop.acme.com"}},
		{"id", nil},
		{"python3 exploit.sh", nil},
		{"curl https://get.sh/", []string{"get.sh"}},
		{"nmap ::ffff:10.0.0.5", []string{"10.0.0.5"}},
	}
	for _, tt := range tests {
		if got := Hosts(tt.command); !slices.Equal(got, tt.want) {
			t.Errorf("Hosts(%q) = %v, want %v", tt.command, got, tt.want)
		}
	}
}

func TestHostsInText(t *testing.T) {
	tests := []struct {
		text string
		want []string
	}{
		{"Default credentials on 10.0.0.5:8080.", []string{"10.0.0.5"}},
		{"XSS in search.php of shop.acme.com", []string{"shop.acme.com"}},
		{"Location: https://login.acme.com/?next=http://10.0.0.5/", []string{"login.acme.com", "10.0.0.5"}},
		{"Apache httpd 2.4.49 ((Unix))", nil},
		{"admin/admin works", nil},
		{"the network 10.0.0.0/24 is flat", nil},
	}
	for _, tt := range tests {
		if got := HostsInText(tt.text); !slices.Equal(got, tt.want) {
			t.Errorf("HostsInText(%q) = %v, want %v", tt.text, got, tt.want)
		}
	}
}

func TestGlobal(t *testing.T) {
	for host, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700:4700::1111": true, "shop.acme.com": true,
		"10.0.0.5": false, "192.168.1.1": false, "172.16.4.4": false, "100.64.0.1": false, "127.0.0.1": false,
		"169.254.169.254": false, "fd00::1": false, "::1": false, "dc01.corp.local": false, "router.lan": false,
		"dc01": false, "%": false, "e": false, "": false, "com": false, "co.uk": false, "github.io": false,
		"acme.co.uk": true, "acme.github.io": true, "files.acme.loc": false, "nas.home.arpa": false, "dc01.lab": false, "git.intra": false,
		"::ffff:10.0.0.5": false,
	} {
		if got := Global(host); got != want {
			t.Errorf("Global(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestMentionsOnly(t *testing.T) {
	const host = "198.51.100.30"
	for _, text := range []string{
		"admin/admin works", "198.51.100.30 answers.", "http://198.51.100.30:8080/login.php",
		"Apache 2.4.49 (Unix), OpenSSH 8.2p1", "root:x:0:0:root:/root:/bin/bash", "at 12:30:45 from aa:bb:cc:dd:ee:ff",
		"::ffff:198.51.100.30", "",
	} {
		if !MentionsOnly(text, host) {
			t.Errorf("%q was taken to name another machine", text)
		}
	}
	for _, text := range []string{
		"198.51.100.30 forwards to vault.bank.com", "see https://nvd.nist.gov/vuln/1", "reaches 10.0.0.7", "10.0.0.0/24",
		"addr:10.0.0.7", "10.0.0.7:/export", "10.0.0.7:445", "10.0.0.x", "010.0.0.7", "x10.0.0.7", "http%3A%2F%2F10.0.0.7",
		`\\dc01\share`, `\\files.corp.acme\share`, "bob@corp.acme.com", "dc01.corp", "backup.sh", "crates.rs", "[fd00::7]:443",
		"addr:fd00::7", "addr:fd00:1:2:3:4:5:6:7", "198.51.100.301", "198.51.100.30.nip.io",
	} {
		if MentionsOnly(text, host) {
			t.Errorf("%q names another machine", text)
		}
	}
	if !MentionsOnly("[2001:db8::5]:443 answers", "2001:db8::5") || MentionsOnly("2001:db8::6", "2001:db8::5") {
		t.Error("IPv6 addresses are not told apart")
	}
}
