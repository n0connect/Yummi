package scope

import "testing"

func TestOutputProgram(t *testing.T) {
	for command, want := range map[string]string{
		"nmap -sV 10.0.0.5": "nmap",
		"/usr/bin/nmap -sV 10.0.0.5 | tee scan.txt | grep open": "nmap",
		"sudo timeout 60 nmap -sV 10.0.0.5":                     "nmap",
		"cd /workspace && echo start; nmap 10.0.0.5":            "nmap",
		"cat hosts.txt | httpx -silent":                         "httpx",
		"nuclei -u http://10.0.0.5  [saves output to /tmp/x]":   "nuclei",
		// Whatever a page or a file holds may look like the output of any tool.
		"curl -s http://10.0.0.5/nuclei":                   "curl",
		"curl -s http://10.0.0.5/ | grep nuclei":           "curl",
		"curl -s http://10.0.0.5/; nuclei -u http://a.com": "",
		"echo $(curl -s http://10.0.0.5/); nmap 10.0.0.5":  "",
		"grep open page.html; nmap 10.0.0.5":               "",
		"cat page.html && nuclei -u http://10.0.0.5":       "",
		"{ curl -s http://10.0.0.5/; nmap 10.0.0.5; }":     "",
		"$TOOL 10.0.0.5":                  "",
		"term_run[t1]: nmap -sV 10.0.0.5": "term_run[t1]:",
		"nmap 'unclosed":                  "",
		"":                                "",
	} {
		if got := OutputProgram(command); got != want {
			t.Errorf("OutputProgram(%q) = %q, want %q", command, got, want)
		}
	}
}
