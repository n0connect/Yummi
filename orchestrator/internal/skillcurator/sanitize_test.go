package skillcurator

import (
	"strings"
	"testing"
)

func TestSanitizedTextHoldsNoCredential(t *testing.T) {
	for text, secrets := range map[string][]string{
		"Authorization: Bearer Example-Token1":                                       {"Bearer", "Example-Token1"},
		`password="Example\"Pass1 tail" done`:                                        {"Example", "Pass1", "tail"},
		"secret='Example Pass1":                                                      {"Example", "Pass1"},
		`password='abc\' token='Real Example-Pass1'`:                                 {"abc", "Real", "Example-Pass1"},
		"Proxy-Authorization: Basic RXhhbXBsZQ==":                                    {"Basic", "RXhhbXBsZQ"},
		"Cookie: sid=Example-Pass1; csrf=Example-Pass2":                              {"Example-Pass1", "Example-Pass2"},
		"Set-Cookie: sid=Example-Pass1; Path=/; HttpOnly":                            {"Example-Pass1"},
		`curl -H 'Authorization: Digest username="bob", response="Example-Pass1"' x`: {"bob", "Example-Pass1"},
		`sent {"password":"Example-Pass1","token": 918273}`:                          {"Example-Pass1", "918273"},
		"cracked $6$ExampleSalt$ExampleHashExampleHashExampleHash00":                 {"ExampleHash"},
	} {
		got := sanitizeTrajectoryText(text, 1000)
		for _, secret := range secrets {
			if strings.Contains(got, secret) {
				t.Errorf("%q kept %q: %s", text, secret, got)
			}
		}
		if !strings.Contains(got, redacted) {
			t.Errorf("%q has no placeholder: %s", text, got)
		}
		if again := sanitizeTrajectoryText(got, 1000); again != got {
			t.Errorf("sanitizing %q again gave %q", got, again)
		}
	}
}

func TestSanitizedHeaderKeepsTheRestOfTheCommand(t *testing.T) {
	got := sanitizeTrajectoryText(`curl -H "Cookie: a=1; b=2" -s -o out`, 1000)
	if want := `curl -H "Cookie: <REDACTED>" -s -o out`; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
