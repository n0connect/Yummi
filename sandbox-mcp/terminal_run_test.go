package main

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/n0connect/yummi/shared/toolspec"
)

// What term_run must get right does not depend on which tool runs, so these tests
// name the behaviour of a program (reads keys, keeps its own prompt, shows none)
// and use the smallest real program that has it.

const testPrompt = `[\w.-]+@[\w.-]+:[^\n]*\$ `

func runCommandIn(t *testing.T, ctx context.Context, id, command string, timeoutSecs int) (string, time.Duration) {
	t.Helper()
	started := time.Now()
	res, _, err := termRunHandler(ctx, nil, toolspec.TermRunArgs{ID: id, Command: command, TimeoutSecs: timeoutSecs})
	return resultText(t, res, err), time.Since(started)
}

func screenOf(t *testing.T, ctx context.Context, id string) string {
	t.Helper()
	pane, err := capturePane(ctx, id, wholeScrollback, false)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	return pane
}

func TestTerminalRun_ScreenShowsOnlyCommandsAndOutput(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)
	runCommandIn(t, ctx, id, "echo one", 10)
	runCommandIn(t, ctx, id, "sh -c 'exit 3'", 10)

	want := regexp.MustCompile(`^` + testPrompt + `echo one\none\n\n?` + testPrompt + `sh -c 'exit 3'\n\n?` + testPrompt + `\s*$`)
	if screen := screenOf(t, ctx, id); !want.MatchString(screen) {
		t.Errorf("the screen shows more than the commands and their output:\n%s", screen)
	}
}

func TestTerminalRun_ReportsTheEndOfEveryKindOfCommand(t *testing.T) {
	skipIfNoTmux(t)
	for _, tc := range []struct{ name, command, exit, output string }{
		{"reads the keyboard", `bash -c 'read -r -t 1 x; echo "got=[$x]"; exit 4'`, "exit=4", "\ngot=[]"},
		{"drops waiting keys", `python3 -c 'import termios,time; time.sleep(.5); termios.tcflush(0, termios.TCIFLUSH); print("flushed")'`, "exit=0", "\nflushed"},
		{"switches the terminal to raw keys", `python3 -c 'import tty,termios; m=termios.tcgetattr(0); tty.setraw(0); termios.tcsetattr(0,termios.TCSADRAIN,m); print("raw")'`, "exit=0", "\nraw"},
		{"ends without a newline", "printf no-newline", "exit=0", "\nno-newline"},
		{"several lines", "echo first\nsleep 1\necho last; false", "exit=1", "\nlast"},
		{"here document", "cat <<'X'\nbody $HOME\nX", "exit=0", "\nbody $HOME"},
		{"clears the screen", "clear; echo after", "exit=0", "after"},
		{"only a comment", "# nothing to do", "exit=0", ""},
		{"syntax error", "echo )", "exit=2", "syntax error"},
		{"prints a prompt of its own", `echo 'x@y:~$ '; echo tail`, "exit=0", "\ntail"},
		{"changes the prompt", "PS1='new> '", "exit=0", ""},
		{"changes to an odd directory", `mkdir -p "/tmp/ğ #{pane_id} %H" && cd /tmp/ğ*`, "exit=0", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			id := openTempSession(t, ctx)
			runCommandIn(t, ctx, id, "echo before", 10)
			out, took := runCommandIn(t, ctx, id, tc.command, 20)
			if !strings.Contains(out, tc.exit+")") || !strings.Contains(out, tc.output) {
				t.Errorf("want %s and %q, got after %s:\n%s", tc.exit, tc.output, took, out)
			}
			if took > restWindow {
				t.Errorf("took %s: the end was guessed from silence, not reported", took)
			}
			if tc.name != "clears the screen" && strings.Contains(out, "before") {
				t.Errorf("output of the previous command is included:\n%s", out)
			}
			if lines := strings.Split(out, "\n"); regexp.MustCompile(`^` + testPrompt + `$`).MatchString(lines[len(lines)-1]) {
				t.Errorf("the next prompt is part of the output:\n%s", out)
			}
			if out, _ = runCommandIn(t, ctx, id, "echo still-usable", 10); !strings.Contains(out, "exit=0") {
				t.Errorf("the session is not usable afterwards:\n%s", out)
			}
		})
	}
}

// A program with its own prompt gets the command and nothing else, and the call
// returns when the prompt is back. Leaving it gives its exit status.
func TestTerminalRun_InsideAProgramWithAPrompt(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	for _, tc := range []struct{ name, start, command, want, leave string }{
		{"shell", "env PS1='inner# ' bash --norc", "echo $((6*7))", "42", "exit 5"},
		{"interpreter", "env PYTHON_BASIC_REPL=1 python3 -q", "print(6*7)", "42", "raise SystemExit(5)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			id := openTempSession(t, ctx)
			out, _ := runCommandIn(t, ctx, id, tc.start, 30)
			if !strings.Contains(out, "wait for input") {
				t.Fatalf("starting the program: %s", out)
			}
			out, took := runCommandIn(t, ctx, id, tc.command, 20)
			if !strings.Contains(out, "at its prompt again") || !strings.Contains(out, "\n"+tc.want) || took > restWindow {
				t.Errorf("got after %s:\n%s", took, out)
			}
			if strings.Contains(out, "exit=") {
				t.Errorf("claims an exit status it cannot know:\n%s", out)
			}
			if out, _ = runCommandIn(t, ctx, id, tc.leave, 20); !strings.Contains(out, "exit=5") {
				t.Errorf("leaving the program: %s", out)
			}
		})
	}
}

// What a connection without a prompt gets typed goes to the other side as it is.
func TestTerminalRun_InsideAProgramWithoutAPrompt(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)
	file := "/tmp/received-" + nonceHex()
	no := false
	if res, _, err := termRunHandler(ctx, nil, toolspec.TermRunArgs{ID: id, Command: "cat > " + file, Wait: &no}); err != nil || res.IsError {
		t.Fatalf("start: %v %v", err, res)
	}
	time.Sleep(300 * time.Millisecond)
	if out, _ := runCommandIn(t, ctx, id, "id; whoami", 20); !strings.Contains(out, "shows no prompt") {
		t.Errorf("got:\n%s", out)
	}
	if _, _, err := termKeysHandler(ctx, nil, toolspec.TermKeysArgs{ID: id, Keys: "C-d"}); err != nil {
		t.Fatal(err)
	}
	if out, _ := runCommandIn(t, ctx, id, "od -c "+file, 10); !strings.Contains(out, "0000000   i   d   ;       w   h   o   a   m   i  \\n\n0000013") {
		t.Errorf("the program received more than the command:\n%s", out)
	}
}

// An open quote, a question from the shell: it waits, so the call says so at once
// instead of holding the agent until the timeout.
func TestTerminalRun_SaysWhenInputIsWanted(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	for _, command := range []string{"echo 'never closed", "read -r -p 'Sure? ' answer"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			id := openTempSession(t, ctx)
			out, took := runCommandIn(t, ctx, id, command, 60)
			if !strings.Contains(out, "wait for input") || took > askWindow {
				t.Errorf("got after %s:\n%s", took, out)
			}
		})
	}
}

// Typed while the shell is busy, the command waits its turn; the result is its own
// and not that of the command before it.
func TestTerminalRun_TypedAheadOfABusyShell(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)
	no := false
	if _, _, err := termRunHandler(ctx, nil, toolspec.TermRunArgs{ID: id, Command: "sleep 1; (exit 9)", Wait: &no}); err != nil {
		t.Fatal(err)
	}
	if out, _ := runCommandIn(t, ctx, id, "echo mine; (exit 6)", 20); !strings.Contains(out, "exit=6") || !strings.Contains(out, "\nmine") {
		t.Errorf("got:\n%s", out)
	}
}

func TestTerminalRun_SilentCommandIsStillRunning(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)
	if out, took := runCommandIn(t, ctx, id, "sleep 30", 5); !strings.Contains(out, "still running") || took < 5*time.Second {
		t.Errorf("got after %s:\n%s", took, out)
	}
}

func TestTerminalRun_ShellThatEndsClosesTheSession(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)
	if out, _ := runCommandIn(t, ctx, id, "exit", 10); !strings.Contains(out, "session is closed") {
		t.Errorf("got:\n%s", out)
	}
}

// The report of an earlier command that arrives just after the new one was typed
// must not pass for the end of the new one while that is running.
func TestJudge_LateReportOfTheCommandBefore(t *testing.T) {
	const shell, child = 10, 20
	before := look{prompts: 3, shell: shell, row: 5}
	now := look{prompts: 4, shell: shell, row: 7, prompt: "a@b:~$ ", program: "sleep"}
	if verdict, _ := judge(before, now, child, child, true, askWindow); strings.Contains(verdict, "completed") {
		t.Errorf("a running command was reported as %q", verdict)
	}
}

// Between two typed lines the shell prompts too, and on a loaded machine that
// prompt can stand still for a while.
func TestJudge_PromptWithTypedInputLeftIsNotTheEnd(t *testing.T) {
	const shell = 10
	before := look{prompts: 3, shell: shell, row: 5, cursor: "a@b:~$ "}
	now := look{prompts: 4, shell: shell, row: 7, cursor: "a@b:~$ ", prompt: "a@b:~$ ", typed: true}
	if verdict, _ := judge(before, now, shell, shell, true, pollInterval); verdict != "" {
		t.Errorf("a prompt with typed lines left was reported as %q", verdict)
	}
	now.typed = false
	if verdict, _ := judge(before, now, shell, shell, true, pollInterval); verdict != "completed (exit=0)" {
		t.Errorf("the last prompt was reported as %q", verdict)
	}
}

// A command typed right behind an EARLIER, still-running, silent job (one the
// agent itself is not watching through this call) must not be mistaken for a
// target that will never show a prompt: both look identical for a while (no
// cursor, nothing changes), but the first resolves on its own once the earlier
// job ends, well within askWindow. Reproduces a real failure against the live
// sandbox: `sleep 5 && echo SLOW_DONE` was still in its first few seconds when
// `echo RECOVERED` got typed right behind it.
func TestJudge_BusyWithAnEarlierSilentJobIsNotADeadEnd(t *testing.T) {
	const shell = 10
	before := look{prompts: 1, shell: shell, row: 1, cursor: "", program: "sleep"}
	now := before // sleep is still running: nothing has moved
	if verdict, _ := judge(before, now, shell, shell, true, restWindow+time.Second); verdict != "" {
		t.Errorf("a shell still busy with an earlier job was judged %q after only %s quiet", verdict, restWindow+time.Second)
	}
	if verdict, _ := judge(before, now, shell, shell, true, askWindow+time.Second); verdict == "" {
		t.Error("never admits the wait is ambiguous, even past askWindow")
	}
}
