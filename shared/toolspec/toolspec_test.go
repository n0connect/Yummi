package toolspec

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func inWordlists(name string) (string, error) { return WordlistPath(WordlistDir, name) }

func command(t *testing.T, name string, args map[string]any) (Command, error) {
	t.Helper()
	tool, ok := Lookup(name)
	if !ok {
		t.Fatalf("no tool %s", name)
	}
	return tool.Build(args, inWordlists)
}

func TestCommand(t *testing.T) {
	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"nmap_scan", map[string]any{"target": "10.0.0.5", "service_detection": true, "default_scripts": true, "ports": "1-1000"}, "nmap -sV -sC -p 1-1000 10.0.0.5"},
		{"nmap_scan", map[string]any{"target": "10.0.0.5", "ports": "top-25"}, "nmap --top-ports 25 10.0.0.5"},
		{"nmap_scan", map[string]any{"target": "10.0.0.5", "ports": "Top100"}, "nmap --top-ports 100 10.0.0.5"},
		{"whatweb_scan", map[string]any{"url": "http://x", "aggression": 3}, "whatweb -a 3 http://x"},
		{"curl_probe", map[string]any{"url": "http://x", "method": "POST", "headers": []string{"A: b", " "}, "data": "k=v"}, "curl -s -i -X POST -H A: b -d k=v http://x"},
		{"curl_probe", map[string]any{"url": "http://x", "headers_only": true, "follow_redirects": true}, "curl -s -I -L http://x"},
		{"gobuster_dir", map[string]any{"url": "http://x", "wordlist": "common.txt", "extensions": "php"}, "gobuster dir -u http://x -w /wordlists/common.txt -x php"},
		{"gobuster_dir", map[string]any{"url": "http://x", "wordlist": "/wordlists/common.txt"}, "gobuster dir -u http://x -w /wordlists/common.txt"},
		{"ffuf_fuzz", map[string]any{"url": "http://x/", "wordlist": "/wordlists/common.txt"}, "ffuf -u http://x/FUZZ -w /wordlists/common.txt -s"},
		{"ffuf_fuzz", map[string]any{"url": "http://x/", "wordlist": "common.txt"}, "ffuf -u http://x/FUZZ -w /wordlists/common.txt -s"},
		{"ffuf_fuzz", map[string]any{"url": "http://x", "wordlist": "a/b.txt", "data": "p=FUZZ"}, "ffuf -u http://x -w /wordlists/a/b.txt -s -d p=FUZZ"},
		{"amass_enum", map[string]any{"domain": "example.com", "passive": true}, "/usr/lib/amass/amass enum -d example.com -passive"},
		{"nuclei_scan", map[string]any{"target": "/work/hosts.txt", "tags": "cve"}, "nuclei -l /work/hosts.txt -c 15 -rate-limit 50 -bulk-size 50 -timeout 5 -retries 1 -tags cve -silent"},
		{"hydra_bruteforce", map[string]any{"target": "10.0.0.5", "service": "ssh", "user": "admin", "pass_list": "p.txt"}, "hydra -l admin -P /wordlists/p.txt 10.0.0.5 ssh"},
		{"medusa_bruteforce", map[string]any{"target": "10.0.0.5", "module": "ssh", "user_list": "u.txt", "pass_list": "p.txt"}, "medusa -h 10.0.0.5 -U /wordlists/u.txt -P /wordlists/p.txt -M ssh"},
		{"snmpwalk_enum", map[string]any{"target": "10.0.0.5"}, "snmpwalk -v2c -c public 10.0.0.5"},
		{"dalfox_scan", map[string]any{"url": "http://x?p=1"}, "dalfox url http://x?p=1 --silence --no-color"},
		{"radare2_disasm", map[string]any{"file": "/bin/ls"}, "r2 -q -c aaa; afl /bin/ls"},
		{"katana_crawl", map[string]any{"url": "http://x"}, "katana -u http://x -d 2 -jc -silent"},
		{"jsluice_scan", map[string]any{"url": "http://x/a.js", "mode": "other"}, "jsluice urls http://x/a.js"},
		{"screenshot_triage", map[string]any{"target": "/w/h.txt", "output_dir": "/w/shots/"}, "httpx -l /w/h.txt -silent -ss -system-chrome -srd /w/shots -sc -title -td -server -fr"},
	}
	for _, c := range cases {
		cmd, err := command(t, c.tool, c.args)
		if err != nil {
			t.Errorf("%s %v: %v", c.tool, c.args, err)
			continue
		}
		if got := cmd.Program + " " + strings.Join(cmd.Args, " "); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.tool, got, c.want)
		}
	}
}

func TestCommandRefuses(t *testing.T) {
	cases := []struct {
		name, tool string
		args       map[string]any
	}{
		{"flag as target", "nmap_scan", map[string]any{"target": "--script=/tmp/evil.nse"}},
		{"flag as method", "curl_probe", map[string]any{"url": "http://x", "method": "-K"}},
		{"flag as header", "curl_probe", map[string]any{"url": "http://x", "headers": []string{"--data=@/etc/passwd"}}},
		{"flag as match codes", "ffuf_fuzz", map[string]any{"url": "http://x", "wordlist": "a.txt", "match_codes": "-mc"}},
		{"wordlist outside", "gobuster_dir", map[string]any{"url": "http://x", "wordlist": "../../etc/passwd"}},
		{"prefixed wordlist traversal", "gobuster_dir", map[string]any{"url": "http://x", "wordlist": "/wordlists/../etc/passwd"}},
		{"absolute wordlist", "gobuster_dir", map[string]any{"url": "http://x", "wordlist": "/etc/passwd"}},
		{"no user", "hydra_bruteforce", map[string]any{"target": "h", "service": "ssh", "pass_list": "p.txt"}},
		{"unknown argument", "nikto_scan", map[string]any{"host": "http://x", "tuned": true}},
		{"half a number", "katana_crawl", map[string]any{"url": "http://x", "depth": 3.7}},
	}
	for _, c := range cases {
		if cmd, err := command(t, c.tool, c.args); err == nil {
			t.Errorf("%s: got %v, want an error", c.name, cmd)
		}
	}
	for _, tool := range Programs() {
		if cmd, err := tool.Build(map[string]any{}, inWordlists); err == nil {
			t.Errorf("%s runs without any argument: %v", tool.Name, cmd)
		}
	}
}

func TestSchemas(t *testing.T) {
	for name, tool := range byName {
		s, err := tool.Schema()
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if _, known := s.Properties[tool.Target]; tool.Target != "" && !known {
			t.Errorf("%s: its target %q is no argument", name, tool.Target)
		}
		model, err := tool.ModelSchema()
		if err != nil {
			t.Fatal(err)
		}
		text, err := json.Marshal(model)
		if err != nil {
			t.Fatal(err)
		}
		for _, unwanted := range []string{"additionalProperties\":false", "null", "alias for"} {
			if strings.Contains(string(text), unwanted) {
				t.Errorf("%s: the model reads %q in %s", name, unwanted, text)
			}
		}
	}
	open, _ := Lookup("browser_open")
	model, _ := open.ModelSchema()
	if !slices.Equal(model.Required, []string{"url"}) || model.Properties["wait_ms"] == nil {
		t.Errorf("browser_open: required %v, properties %v", model.Required, model.Properties)
	}
	if full, _ := open.Schema(); full.Properties["uri"] == nil {
		t.Error("the server no longer takes the other name of url")
	}
}

func TestRefuseFlag(t *testing.T) {
	cases := []struct {
		value   string
		wantErr bool
	}{
		{"10.0.0.1", false},
		{"example.com", false},
		{"http://example.com/path", false},
		{"--script=/tmp/evil.nse", true},
		{"-oN /tmp/out.txt", true},
		{"-K /tmp/curlrc", true},
		{"-", true}, // no legitimate target/url is a bare dash either
	}
	for _, tc := range cases {
		err := RefuseFlag("target", tc.value)
		if tc.wantErr && err == nil {
			t.Errorf("RefuseFlag(%q): expected an error, got nil", tc.value)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("RefuseFlag(%q): unexpected error: %v", tc.value, err)
		}
	}
}
