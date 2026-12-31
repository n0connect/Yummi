package scope

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// Every program that can write a command, over every way to a shell. A real shell says
// which of the lines run it; the target has to be found in each of those.
func TestTargetsOnEveryWayToAShell(t *testing.T) {
	const command, target, ran = "echo RAN http://api.example.com", "api.example.com", "RAN http"
	writers := []string{
		`echo '` + command + `'`,
		`printf '%s\n' '` + command + `'`,
		`perl -e 'print "` + command + `\n"'`,
		`perl -e 'print qq(` + command + `)'`,
		`awk 'BEGIN{print "` + command + `"}'`,
		`echo x | sed 's|x|` + command + `|'`,
		"cat <<'E'\n" + command + "\nE\n",
	}
	ways := []string{
		"{ WRITER\n} | sh", "( WRITER\n) | { bash; }", "{ WRITER\n} | tee /dev/null | (sh -s)", "{ WRITER\n} | command bash", "{ WRITER\n} | env -i /bin/sh",
		"bash <(WRITER\n)", "bash < <(WRITER\n)", "{ WRITER\n} > >(sh)", "source <(WRITER\n)",
		"bash -ec \"$(WRITER\n)\"", "eval \"$(WRITER\n)\"", "x=$(WRITER\n); sh -c -e \"$x\"", "bash <<< \"$(WRITER\n)\"",
		"f=$(mktemp); { WRITER\n} > $f; sh $f; unlink $f",
	}
	run := 0
	for _, way := range ways {
		for _, writer := range writers {
			line := strings.Replace(way, "WRITER", writer, 1)
			if out, _ := exec.Command("bash", "-c", line).Output(); !strings.Contains(string(out), ran) {
				t.Logf("no shell runs the command in %q: %q", line, out)
				continue
			}
			run++
			if got := ExtractTargets(line); !slices.Contains(got, target) {
				t.Errorf("a shell runs the command in %q, but ExtractTargets finds %v", line, got)
			}
		}
	}
	// Old versions of Bash cannot source a substitution; everything else has to run.
	if least := (len(ways) - 1) * len(writers); run < least {
		t.Errorf("only %d lines ran, want at least %d", run, least)
	}
}
