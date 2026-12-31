package executor

import (
	"errors"
	"testing"
)

func TestHostForScopeReducesURLsToHosts(t *testing.T) {
	cases := map[string]string{
		"http://198.51.100.10":                  "198.51.100.10",
		"http://198.51.100.10:8080/cgi-bin/x?y": "198.51.100.10",
		"https://lab.example.test/admin/":       "lab.example.test",
		"http://lab.example.test:FUZZ/":         "lab.example.test",
		"http://%6cab.example.test/%zz":         "lab.example.test",
		"http://a@b.test@lab.example.test/":     "lab.example.test",
		"198.51.100.10":                         "198.51.100.10",
		"lab.example.test":                      "lab.example.test",
	}
	for in, want := range cases {
		if got, err := hostForScope(in); got != want || err != nil {
			t.Errorf("hostForScope(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
}

// A browser and curl connect to different hosts here, so none of them may be checked
// in place of the other.
func TestHostForScopeRefusesDisputedURLs(t *testing.T) {
	for _, target := range []string{
		`http://evil.example\@lab.example.test/`, `http://evil.example:80\@lab.example.test/`, "http://evil.example\t@lab.example.test/",
		"http://lab.ex\nample.test/", "http://evil.example%2F.lab.example.test/", "http://evil.example;lab.example.test/", "http:///lab.example.test",
	} {
		if got, err := hostForScope(target); !errors.Is(err, ErrOutOfScope) {
			t.Errorf("hostForScope(%q) = %q, %v, want a refusal", target, got, err)
		}
	}
}
