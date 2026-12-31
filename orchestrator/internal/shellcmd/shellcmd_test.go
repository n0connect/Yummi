package shellcmd

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

// commands returns every simple command that Walk finds in line, and what it could
// not read.
func commands(line string) (found, unread []string) {
	Walk(line, func(node syntax.Node) {
		if call, ok := node.(*syntax.CallExpr); ok {
			found = append(found, strings.Join(Words(call), " "))
		}
	}, func(text string) { unread = append(unread, text) })
	return found, unread
}

// A real shell decides which of these lines run "echo RAN".
func TestWalkFindsWhatAShellRuns(t *testing.T) {
	const marker = "RAN"
	lines := []string{
		`echo RAN`, `e\cho RAN`, `'echo' "RAN"`, `echo${IFS}RAN`, `echo $'R\x41N'`, "echo \\\nRAN",
		`bash -c 'echo RAN'`, `bash -ec 'echo RAN'`, `bash -ce 'echo RAN'`, `bash -xEc 'echo RAN'`,
		`bash -c -e 'echo RAN'`, `bash -c +e 'echo RAN'`, `bash -c -- 'echo RAN'`, `bash -e -c 'echo RAN'`,
		`bash -o errexit -c 'echo RAN'`, `bash -c -o errexit 'echo RAN'`, `bash -euo pipefail -c 'echo RAN'`,
		`bash -eco pipefail 'echo RAN'`, `bash --norc -c 'echo RAN'`, `sh -ec 'echo RAN'`, `ba\sh -e\c 'echo RAN'`,
		`"$BASH" -ec 'echo RAN'`, `env bash -ec 'echo RAN'`, `nohup /bin/bash -ce 'echo RAN'`,
		`find / -maxdepth 0 -exec sh -c -e 'echo RAN' \;`, `echo x | xargs -I{} sh -ec 'echo RAN'`,
		`bash -ec 'sh -ec "echo RAN"'`, `bash -c "bash -c \"bash -c 'echo RAN'\""`, `x=$(bash -ec 'echo RAN'); echo "$x"`,
		`eval 'echo RAN'`, `eval -- 'echo RAN'`, `eval echo 'RAN'`, `command eval 'echo RAN'`, `eval "eval 'echo RAN'"`,
		`bash <<< 'echo RAN'`, "bash <<E\necho RAN\nE", "bash -s <<'E'\n'echo' RAN\nE",
		`echo 'echo RAN' | bash`, `echo 'echo RAN' | cat | sh -s`, `printf 'true\necho RAN\n' | env bash`,
		`{ echo 'echo RAN'; } | bash`,
	}
	for _, line := range lines {
		out, err := exec.Command("bash", "-c", line).Output()
		if err != nil || !strings.Contains(string(out), marker) {
			t.Fatalf("the shell does not run %q: %q, %v", line, out, err)
		}
		if found, _ := commands(line); !slices.ContainsFunc(found, func(command string) bool {
			return strings.HasSuffix(command, "echo "+marker) && !strings.Contains(command, " -")
		}) {
			t.Errorf("Walk(%q) finds only %q", line, found)
		}
	}
}

func TestWalkLeavesPlainArgumentsAlone(t *testing.T) {
	for _, line := range []string{
		`curl -sc jar -H 'Origin: https://a.example' http://b.example`,
		`grep -r 'echo RAN' .`,
		`printf 'echo RAN' | grep sh`,
		`printf 'echo RAN' | bash -c 'cat'`,
		`ssh host 'echo RAN'`,
	} {
		found, unread := commands(line)
		if slices.Contains(found, "echo RAN") || slices.Contains(found, "Origin: https://a.example") || len(unread) > 0 {
			t.Errorf("Walk(%q) takes an argument for a command: %q, unread %q", line, found, unread)
		}
	}
}

func TestWalkHandsOverWhatItCannotRead(t *testing.T) {
	if _, unread := commands(`bash -ec 'if then'`); !slices.Equal(unread, []string{"if then"}) {
		t.Errorf("unread = %q, want the broken command", unread)
	}
	deep := "id"
	for range maxDepth + 2 {
		deep = "eval " + deep
	}
	if _, unread := commands(deep); !slices.Equal(unread, []string{"eval id"}) {
		t.Errorf("unread = %q, want what lies below %d shells", unread, maxDepth)
	}
}

// A line may come from a model that a web page has talked into anything.
func TestWalkStaysCheapOnHostileLines(t *testing.T) {
	const size = 5000
	for name, line := range map[string]string{
		"pipes into shells": "echo 'echo x | sh | sh | sh'" + strings.Repeat(" | sh", size),
		"evals":             strings.Repeat("eval ", size) + "id",
		"options":           "bash " + strings.Repeat("-c ", size) + "id",
	} {
		nodes := 0
		Walk(line, func(syntax.Node) { nodes++ }, func(string) {})
		if limit := 100 * size; nodes > limit {
			t.Errorf("%s: %d nodes for %d words", name, nodes, size)
		}
	}
}

func TestProgram(t *testing.T) {
	for line, want := range map[string]string{
		"/usr/bin/nmap -sV host": "nmap", "sudo -n timeout 30s nmap host": "nmap", "env A=1 bash": "bash", "$TOOL host": "", "sudo": "",
	} {
		file, err := Parse(line)
		if err != nil {
			t.Fatal(err)
		}
		if got := Program(file.Stmts[0].Cmd.(*syntax.CallExpr)); got != want {
			t.Errorf("Program(%q) = %q, want %q", line, got, want)
		}
	}
}
