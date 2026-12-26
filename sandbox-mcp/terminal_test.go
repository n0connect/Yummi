package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/n0connect/yummi/shared/capped"
	"github.com/n0connect/yummi/shared/toolspec"
)

// These tests drive a REAL tmux server (no mocks — per project rule the tool
// under test is exercised against the real dependency). They self-skip when
// tmux is not installed, matching the codebase's live-harness pattern.

func skipIfNoTmux(t *testing.T) {
	t.Helper()
	if !tmuxAvailable() {
		t.Skip("tmux not installed — skipping terminal-session integration tests")
	}
}

// resultText pulls the text payload out of an MCP tool result, failing the
// test if the tool reported an error result.
func resultText(t *testing.T, res *mcp.CallToolResult, err error) string {
	t.Helper()
	text := contentText(t, res, err)
	if res.IsError {
		t.Fatalf("tool reported error: %s", text)
	}
	return text
}

// contentText is resultText for a result that may report an error.
func contentText(t *testing.T, res *mcp.CallToolResult, err error) string {
	t.Helper()
	if err != nil {
		t.Fatalf("handler returned protocol error: %v", err)
	}
	if res == nil || len(res.Content) == 0 {
		t.Fatalf("empty result")
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("expected text content, got %T", res.Content[0])
	}
	return tc.Text
}

// openTempSession opens a uniquely-named session and registers cleanup.
func openTempSession(t *testing.T, ctx context.Context) string {
	t.Helper()
	label := fmt.Sprintf("test_%s", nonceHex())
	res, _, err := termOpenHandler(ctx, nil, toolspec.TermOpenArgs{Label: label})
	resultText(t, res, err)
	t.Cleanup(func() {
		_, _, _ = termCloseHandler(context.Background(), nil, toolspec.TermIDArg{ID: label})
	})
	return label
}

func TestTerminal_RunCommandWaitsAndReturnsExit(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)

	res, _, err := termRunHandler(ctx, nil, toolspec.TermRunArgs{ID: id, Command: "echo hello-yummi"})
	out := resultText(t, res, err)

	if !strings.Contains(out, "exit=0") {
		t.Errorf("expected exit=0, got: %q", out)
	}
	if !strings.Contains(out, "hello-yummi") {
		t.Errorf("expected command output in result, got: %q", out)
	}
	if strings.Contains(out, "__YUMMI_") {
		t.Errorf("sentinel markers leaked into output: %q", out)
	}
}

func TestTerminal_NonZeroExitCaptured(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)

	res, _, err := termRunHandler(ctx, nil, toolspec.TermRunArgs{ID: id, Command: "sh -c 'exit 7'"})
	out := resultText(t, res, err)
	if !strings.Contains(out, "exit=7") {
		t.Errorf("expected exit=7, got: %q", out)
	}
}

// The defining property: a session is a persistent shell, so state set by one
// command is visible to the next. This is what the one-shot capture.go path
// cannot do.
func TestTerminal_SessionStatePersistsAcrossRuns(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)

	if _, _, err := termRunHandler(ctx, nil, toolspec.TermRunArgs{ID: id, Command: "YUMMI_MARKER=persisted_ok"}); err != nil {
		t.Fatalf("set var: %v", err)
	}
	res, _, err := termRunHandler(ctx, nil, toolspec.TermRunArgs{ID: id, Command: "echo value=$YUMMI_MARKER"})
	out := resultText(t, res, err)
	if !strings.Contains(out, "value=persisted_ok") {
		t.Errorf("expected persisted env var, got: %q", out)
	}
}

// Fire-and-return + term_wait(pattern) is the interactive path: a command that
// produces output later is observed by waiting for a pattern, not by blocking.
func TestTerminal_FireAndWaitForPattern(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)

	no := false
	res, _, err := termRunHandler(ctx, nil, toolspec.TermRunArgs{ID: id, Command: "sleep 1 && echo READY_TOKEN", Wait: &no})
	resultText(t, res, err) // fire-and-return acknowledged

	res, _, err = termWaitHandler(ctx, nil, toolspec.TermWaitArgs{ID: id, Pattern: "READY_TOKEN", TimeoutSecs: 10})
	out := resultText(t, res, err)
	if !strings.Contains(out, "matched pattern") || !strings.Contains(out, "READY_TOKEN") {
		t.Errorf("expected pattern match on READY_TOKEN, got: %q", out)
	}
}

// term_keys C-c must interrupt a running command so the prompt returns — the
// "etkileşim" verb. Proven by a subsequent waiting run completing quickly.
func TestTerminal_KeysInterruptRunningCommand(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)

	no := false
	if _, _, err := termRunHandler(ctx, nil, toolspec.TermRunArgs{ID: id, Command: "sleep 60", Wait: &no}); err != nil {
		t.Fatalf("start sleep: %v", err)
	}
	time.Sleep(500 * time.Millisecond)

	if _, _, err := termKeysHandler(ctx, nil, toolspec.TermKeysArgs{ID: id, Keys: "C-c"}); err != nil {
		t.Fatalf("send C-c: %v", err)
	}
	time.Sleep(300 * time.Millisecond)

	res, _, err := termRunHandler(ctx, nil, toolspec.TermRunArgs{ID: id, Command: "echo AFTER_INTERRUPT", TimeoutSecs: 8})
	out := resultText(t, res, err)
	if !strings.Contains(out, "exit=0") || !strings.Contains(out, "AFTER_INTERRUPT") {
		t.Errorf("prompt did not return after C-c (interrupt failed), got: %q", out)
	}
}

func TestTerminal_ListAndClose(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)

	res, _, err := termListHandler(ctx, nil, struct{}{})
	out := resultText(t, res, err)
	if !strings.Contains(out, id) {
		t.Errorf("expected session %q in list, got: %q", id, out)
	}

	res, _, err = termCloseHandler(ctx, nil, toolspec.TermIDArg{ID: id})
	resultText(t, res, err)

	// After close, a run against it must fail cleanly.
	res, _, _ = termRunHandler(ctx, nil, toolspec.TermRunArgs{ID: id, Command: "echo x"})
	if res == nil || !res.IsError {
		t.Errorf("expected error running against closed session")
	}
}

func TestTerminal_RejectsInvalidID(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	for _, bad := range []string{"-flag", "has space", "dot.name", "a:b", strings.Repeat("x", 50)} {
		res, _, _ := termRunHandler(ctx, nil, toolspec.TermRunArgs{ID: bad, Command: "echo x"})
		if res == nil || !res.IsError {
			t.Errorf("expected rejection of invalid id %q", bad)
		}
	}
}

// term_open is deliberately idempotent on an already-live id (see
// termOpenHandler's doc comment): a client-side retry after a transient
// transport hiccup — which genuinely happens under real concurrent tool
// calls sharing one MCP connection — must not turn "I already succeeded"
// into a hard, unrecoverable error.
func TestTerminal_DuplicateOpenIsIdempotent(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)
	res, _, err := termOpenHandler(ctx, nil, toolspec.TermOpenArgs{Label: id})
	if err != nil {
		t.Fatalf("handler returned protocol error: %v", err)
	}
	if res == nil || res.IsError {
		t.Fatalf("expected re-opening an already-live id %q to succeed, got error result: %v", id, res)
	}
	// The session must still be the SAME live one, still fully usable.
	res2, _, err := termRunHandler(ctx, nil, toolspec.TermRunArgs{ID: id, Command: "echo still-usable"})
	out := resultText(t, res2, err)
	if !strings.Contains(out, "still-usable") {
		t.Errorf("session should still be usable after a duplicate term_open, got: %q", out)
	}
}

func TestTerminal_KeysPreserveSpacesAndPunctuation(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)

	// Test 1: sending command with spaces and flags via term_keys + enter:true
	cmd := "echo HELLO WORLD FROM TERM KEYS"
	res, _, err := termKeysHandler(ctx, nil, toolspec.TermKeysArgs{ID: id, Keys: cmd, Enter: true})
	resultText(t, res, err)

	time.Sleep(300 * time.Millisecond)

	readRes, _, err := termReadHandler(ctx, nil, toolspec.TermReadArgs{ID: id, Lines: 10})
	out := resultText(t, readRes, err)
	if !strings.Contains(out, "HELLO WORLD FROM TERM KEYS") {
		t.Errorf("term_keys stripped spaces or mangled command, got pane output:\n%s", out)
	}

	// Test 2: sending command with quotes, semicolons, and spaces
	cmd2 := `python3 -c "import sys; sys.stdout.write('FLAG_ABC_123\n')"`
	res2, _, err := termKeysHandler(ctx, nil, toolspec.TermKeysArgs{ID: id, Keys: cmd2, Enter: true})
	resultText(t, res2, err)

	time.Sleep(500 * time.Millisecond)

	readRes2, _, err := termReadHandler(ctx, nil, toolspec.TermReadArgs{ID: id, Lines: 10})
	out2 := resultText(t, readRes2, err)
	if !strings.Contains(out2, "FLAG_ABC_123") {
		t.Errorf("term_keys failed on command with quotes/semicolons, got pane output:\n%s", out2)
	}
}

// TestTerminal_KeysWarnsWhenNoReturnPressed locks in the fix for a real bug a
// live model run hit: term_keys never presses Return on its own, so a call
// that omits enter=true (and doesn't embed an Enter-equivalent key itself)
// leaves its text sitting unexecuted — and the model's NEXT term_keys call
// lands right after it on the same line, silently concatenating two commands
// into one garbled one. The fix is deliberately "detect and say so in the
// result", never "silently press Enter for the model" — the latter would
// trade this bug for double-Enters on sequences that already embed one, or
// an unwanted Return after a bare interrupt/navigation key. So every case
// below must leave the actual tmux keystrokes unchanged; only the WARNING
// text in the result may differ.
func TestTerminal_KeysWarnsWhenNoReturnPressed(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)

	const warnSubstr = "NOT executed"

	cases := []struct {
		name     string
		args     toolspec.TermKeysArgs
		wantWarn bool
	}{
		{"plain text with enter=true executes, no warning", toolspec.TermKeysArgs{Keys: "echo a", Enter: true}, false},
		{"plain text with enter omitted warns", toolspec.TermKeysArgs{Keys: "echo b"}, true},
		{"text already embedding the word Enter needs no extra warning", toolspec.TermKeysArgs{Keys: "echo c Enter"}, false},
		{"a bare interrupt key is not itself a Return, warns", toolspec.TermKeysArgs{Keys: "C-c"}, true},
		{"pure key sequence that already ends in Enter, no warning", toolspec.TermKeysArgs{Keys: "Up Enter"}, false},
		{"literal text can never act as Return on its own, warns even though it contains the word Enter", toolspec.TermKeysArgs{Keys: "echo Enter", Literal: true}, true},
		{"literal text with enter=true executes, no warning", toolspec.TermKeysArgs{Keys: "echo d", Literal: true, Enter: true}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.args.ID = id
			res, _, err := termKeysHandler(ctx, nil, tc.args)
			out := resultText(t, res, err)
			gotWarn := strings.Contains(out, warnSubstr)
			if gotWarn != tc.wantWarn {
				t.Errorf("args=%+v: warning present=%v, want %v (result: %q)", tc.args, gotWarn, tc.wantWarn, out)
			}
		})
	}
}

// TestTerminal_KeysConcatenateWithoutReturn reproduces the actual live bug
// end to end: two term_keys calls in a row, neither pressing Return,
// concatenate into one unexecuted, garbled line on the real pane — proving
// the warning above fires for exactly the sequence that caused it, without
// this test itself trying to "fix" the concatenation (that is the model's
// job, now that it's told clearly).
func TestTerminal_KeysConcatenateWithoutReturn(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)

	res1, _, err := termKeysHandler(ctx, nil, toolspec.TermKeysArgs{ID: id, Keys: "echo FIRST"})
	out1 := resultText(t, res1, err)
	if !strings.Contains(out1, "NOT executed") {
		t.Fatalf("expected a no-Return warning on the first call, got: %q", out1)
	}

	res2, _, err := termKeysHandler(ctx, nil, toolspec.TermKeysArgs{ID: id, Keys: " echo SECOND", Enter: true})
	resultText(t, res2, err)
	time.Sleep(300 * time.Millisecond)

	readRes, _, err := termReadHandler(ctx, nil, toolspec.TermReadArgs{ID: id, Lines: 10})
	out := resultText(t, readRes, err)
	// The two commands landed on the SAME line and ran as one, so neither
	// "FIRST" nor "SECOND" appears as echoed output — only the garbled
	// command line itself and (depending on the shell) a "command not
	// found"-style error. This is the bug the warning now calls out.
	if strings.Contains(out, "\nFIRST\n") || strings.Contains(out, "\nSECOND\n") {
		t.Errorf("expected the two un-Entered calls to concatenate into one unexecuted line, got clean separate output:\n%s", out)
	}
}

func TestTerminal_IsTmuxKeyAndSegments(t *testing.T) {
	// Key recognition
	for _, key := range []string{"C-c", "ctrl-c", "Enter", "enter", "Up", "down", "Space", "Tab", "M-x", "S-Up"} {
		if !isTmuxKey(key) {
			t.Errorf("expected isTmuxKey(%q) = true", key)
		}
	}
	for _, notKey := range []string{"find", "/home", "user.txt", "ls", "-la", "python3", "cat", "echo"} {
		if isTmuxKey(notKey) {
			t.Errorf("expected isTmuxKey(%q) = false", notKey)
		}
	}

	// All keys
	if !isAllTmuxKeys("Up Up Enter") {
		t.Error("expected isAllTmuxKeys('Up Up Enter') = true")
	}
	if isAllTmuxKeys("find / -name user.txt") {
		t.Error("expected isAllTmuxKeys('find / -name user.txt') = false")
	}

	// Segmentation
	segs := parseKeySegments("y Enter")
	if len(segs) != 2 || segs[0].text != "y" || segs[0].isKey || segs[1].text != "Enter" || !segs[1].isKey {
		t.Errorf("unexpected parseKeySegments('y Enter'): %+v", segs)
	}

	segs2 := parseKeySegments("find / -name user.txt 2>/dev/null")
	if len(segs2) != 1 || segs2[0].text != "find / -name user.txt 2>/dev/null" || segs2[0].isKey {
		t.Errorf("unexpected parseKeySegments on command: %+v", segs2)
	}
}

// Real tmux verification: term_read preserves ANSI colors only when color=true
// (operator UI path); default term_read, term_run, and term_wait stay colorless.
func TestTerminal_ReadColorOptionCapturesANSIAndDefaultsPlain(t *testing.T) {
	skipIfNoTmux(t)
	ctx := context.Background()
	id := openTempSession(t, ctx)

	runRes, _, err := termRunHandler(ctx, nil, toolspec.TermRunArgs{
		ID:      id,
		Command: `printf '\033[31mKIRMIZI\033[0m\n'`,
	})
	runOut := resultText(t, runRes, err)
	if !strings.Contains(runOut, "KIRMIZI") {
		t.Fatalf("term_run missing expected text: %q", runOut)
	}
	if strings.Contains(runOut, "\x1b[") {
		t.Fatalf("term_run must remain colorless, got %q", runOut)
	}

	plainRes, _, err := termReadHandler(ctx, nil, toolspec.TermReadArgs{ID: id, Lines: 50})
	plainOut := resultText(t, plainRes, err)
	if !strings.Contains(plainOut, "KIRMIZI") {
		t.Fatalf("default term_read missing expected text: %q", plainOut)
	}
	if strings.Contains(plainOut, "\x1b[") {
		t.Fatalf("default term_read (model path) must remain colorless, got %q", plainOut)
	}

	colorRes, _, err := termReadHandler(ctx, nil, toolspec.TermReadArgs{ID: id, Lines: 50, Color: true})
	colorOut := resultText(t, colorRes, err)
	if !strings.Contains(colorOut, "\x1b[31mKIRMIZI") {
		t.Fatalf("color=true term_read must preserve tmux -e ANSI color, got %q", colorOut)
	}

	waitRes, _, err := termWaitHandler(ctx, nil, toolspec.TermWaitArgs{ID: id, Pattern: "KIRMIZI", TimeoutSecs: 5})
	waitOut := resultText(t, waitRes, err)
	if strings.Contains(waitOut, "\x1b[") {
		t.Fatalf("term_wait must remain colorless, got %q", waitOut)
	}
}

func TestTerminal_CapStringDoesNotSplitEscapeSequence(t *testing.T) {
	prefix := strings.Repeat("a", 30)
	// Cut at 14 bytes from the end lands inside "\x1b[38;5;208m" (len 11 + "HELLO!" len 6 = 17).
	s := prefix + "\x1b[38;5;208mHELLO!"
	got := capStringTo(s, 14)
	body := strings.TrimPrefix(got, capped.TruncationMark+"\n")
	if body != "HELLO!" {
		t.Fatalf("capStringTo split escape sequence: got body %q, want %q", body, "HELLO!")
	}

	// Cut landing right on ESC starts cleanly at the complete sequence.
	gotExact := capStringTo(s, len("\x1b[38;5;208mHELLO!"))
	bodyExact := strings.TrimPrefix(gotExact, capped.TruncationMark+"\n")
	if bodyExact != "\x1b[38;5;208mHELLO!" {
		t.Fatalf("capStringTo dropped complete escape at boundary: got %q", bodyExact)
	}

	// Cut landing inside an OSC sequence advances cleanly past ST/BEL.
	osc := prefix + "\x1b]0;long-window-title\x07TAIL"
	gotOSC := capStringTo(osc, 12)
	bodyOSC := strings.TrimPrefix(gotOSC, capped.TruncationMark+"\n")
	if bodyOSC != "TAIL" {
		t.Fatalf("capStringTo split OSC sequence: got %q, want %q", bodyOSC, "TAIL")
	}
}

func TestKeysToSend(t *testing.T) {
	text := func(s string) keySegment { return keySegment{text: s} }
	key := func(s string) keySegment { return keySegment{text: s, isKey: true} }
	cases := []struct {
		args toolspec.TermKeysArgs
		want []keySegment
	}{
		{toolspec.TermKeysArgs{Enter: true}, []keySegment{key("Enter")}},
		{toolspec.TermKeysArgs{Keys: "Up Up Enter"}, []keySegment{key("Up"), key("Up"), key("Enter")}},
		{toolspec.TermKeysArgs{Keys: "Up", Literal: true}, []keySegment{text("Up")}},
		{toolspec.TermKeysArgs{Keys: "echo 'a  b'; Tab", Enter: true}, []keySegment{text("echo 'a  b'; Tab"), key("Enter")}},
		{toolspec.TermKeysArgs{Keys: "y Enter"}, []keySegment{text("y"), key("Enter")}},
	}
	for _, c := range cases {
		if got := keysToSend(c.args); !slices.Equal(got, c.want) {
			t.Errorf("keysToSend(%+v) = %v, want %v", c.args, got, c.want)
		}
	}
}
