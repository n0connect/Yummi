package main

// terminal_run.go types a command into a session and finds out when it is over.
//
// Only the command itself is ever typed. Anything else sent as keystrokes would
// reach whatever reads the keyboard at that moment: a scanner with hotkeys, a
// REPL, a password prompt, a shell on a target. So the session's own shell
// reports every prompt to tmux instead, beside the screen (see agentShellRC),
// and a program that cannot report is judged by what its screen shows.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/n0connect/yummi/shared/toolspec"
)

const (
	// restWindow is how long the screen of the program that was typed into has to
	// stand still before it counts as waiting. A program the command started gets
	// askWindow: a slow download or a blind injection also pauses mid-line.
	restWindow = 3 * time.Second
	askWindow  = 10 * time.Second
)

// agentShellRC starts an agent session's shell: the sandbox's own .bashrc without
// its greeting, a prompt on one line, and a report of every prompt in the pane
// option @yummi_shell: how many prompts so far, the last exit status, whether more
// typed input is waiting to be read, and the prompt itself. The report comes last
// because Kali's .bashrc assigns the first PROMPT_COMMAND anew. The last line
// closes the descriptor this text was read from, or every command would inherit it.
const agentShellRC = `
export YUMMI_QUIET_SHELL=1
if [ -r ~/.bashrc ]; then . ~/.bashrc; fi
PS1='\[\e[36m\]\u@\h\[\e[0m\]:\[\e[32m\]\w\[\e[0m\]\$ '
__yummi_prompts=0
__yummi_report() {
  local code=$? typed=0 prompt=${PS1@P}
  read -t 0 && typed=1
  while [[ $prompt == *$'\001'*$'\002'* ]]; do
    prompt=${prompt%%$'\001'*}${prompt#*$'\002'}
  done
  command tmux set-option -p -t "$TMUX_PANE" @yummi_shell \
    "$((++__yummi_prompts)) $code $typed ${prompt##*$'\n'}"
}
PROMPT_COMMAND+=(__yummi_report)
eval "exec ${BASH_SOURCE[0]##*/}<&-"
`

// agentShell is the command of a new session. Without bash, tmux starts its
// default shell, which reports nothing and is judged by its screen.
func agentShell() []string {
	bash, err := exec.LookPath("bash")
	if err != nil {
		return nil
	}
	return []string{bash, "-c", `exec bash --rcfile <(printf %s "$0")`, agentShellRC}
}

// look is one consistent view of a session, taken in a single tmux call.
type look struct {
	text    string // the visible lines
	history int    // lines in the scrollback
	row     int    // the cursor's line, counted from the top of the scrollback
	cursor  string // the text the cursor stands behind, "" at the start of a line
	shell   int    // process id of the session's shell
	program string // name of the program in the foreground

	prompts int // the shell's last report, see agentShellRC
	exit    int
	typed   bool
	prompt  string
}

const lookFormat = "#{history_size}\t#{cursor_x}\t#{cursor_y}\t#{pane_pid}\t#{pane_current_command}\t#{@yummi_shell}"

// lookAt reads the session. The extra arguments are a further tmux command, which
// runs right behind the reading with nothing in between.
func lookAt(ctx context.Context, id string, then ...string) (look, error) {
	args := []string{"display-message", "-p", "-t", tmuxName(id), lookFormat, ";",
		"capture-pane", "-p", "-J", "-t", tmuxName(id)}
	if len(then) > 0 {
		args = append(append(args, ";"), then...)
	}
	out, err := runTmux(ctx, args...)
	if err != nil {
		return look{}, err
	}
	status, text, _ := strings.Cut(out, "\n")
	return parseLook(status, text)
}

func parseLook(status, text string) (look, error) {
	fields := strings.SplitN(status, "\t", 6)
	if len(fields) != 6 {
		return look{}, newFailure(codeTerminal, "tmux described the session as %q", status)
	}
	var numbers [4]int
	for i := range numbers {
		n, err := strconv.Atoi(fields[i])
		if err != nil {
			return look{}, newFailure(codeTerminal, "tmux described the session as %q", status)
		}
		numbers[i] = n
	}
	l := look{text: text, history: numbers[0], row: numbers[0] + numbers[2], shell: numbers[3], program: fields[4]}
	if numbers[1] > 0 {
		lines := strings.TrimRight(text, "\n")
		l.cursor = lines[strings.LastIndexByte(lines, '\n')+1:]
	}
	// No report yet leaves the zero values: a shell that has shown no prompt.
	if report := strings.SplitN(fields[5], " ", 4); len(report) == 4 {
		l.prompts, _ = strconv.Atoi(report[0])
		l.exit, _ = strconv.Atoi(report[1])
		l.typed = report[2] == "1"
		l.prompt = report[3]
	}
	return l, nil
}

// foreground returns the process group that reads the keys typed into the
// session, or 0 when it cannot be read.
func (l look) foreground() int {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", l.shell))
	if err != nil {
		return 0
	}
	// "pid (name) state ppid pgrp session tty tpgid ...": the name may hold anything.
	fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
	if len(fields) < 6 {
		return 0
	}
	group, _ := strconv.Atoi(fields[5])
	return group
}

// waitForPrompt returns once a new session shows its prompt, so that the first
// command is not echoed before it. A shell that shows none is usable all the same.
func waitForPrompt(ctx context.Context, id string) {
	ctx, cancel := context.WithTimeout(ctx, shellReadyTimeout)
	defer cancel()
	for {
		if l, err := lookAt(ctx, id); err != nil || l.cursor != "" {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pollInterval):
		}
	}
}

// typeCommand types the command and Return as a terminal would paste them: in one
// write, so that no other keys get in between, and with a carriage return for
// every line. It returns the view right before the first key and the process
// group that got the keys.
func typeCommand(ctx context.Context, id, command string) (before look, receiver int, err error) {
	if before, err = lookAt(ctx, id); err != nil {
		return look{}, 0, err
	}
	receiver = before.foreground()
	command = strings.TrimRight(strings.ReplaceAll(command, "\r\n", "\n"), "\n")
	keys := strings.ReplaceAll(command, "\n", "\r") + "\r"
	before, err = lookAt(ctx, id, "send-keys", "-t", tmuxName(id), "-l", "--", keys)
	return before, receiver, err
}

func termRunHandler(ctx context.Context, _ *mcp.CallToolRequest, args toolspec.TermRunArgs) (*mcp.CallToolResult, any, error) {
	id := strings.TrimSpace(args.ID)
	if err := requireSession(ctx, id); err != nil {
		return failResult(err)
	}
	if strings.TrimSpace(args.Command) == "" {
		return refuse("command is required")
	}
	// Serialize against any other term_run/term_keys targeting this SAME
	// session — see sessionLocks' doc comment. Different sessions are
	// unaffected (each gets its own lock).
	lockSession(id)
	defer unlockSession(id)

	before, receiver, err := typeCommand(ctx, id, args.Command)
	if err != nil {
		return failResult(err)
	}
	if args.Wait != nil && !*args.Wait {
		return textResult(fmt.Sprintf("[%s] sent (no wait). Use term_wait/term_read to observe.", id))
	}
	return waitForEnd(ctx, id, before, receiver, resolveTimeout(args.TimeoutSecs, defaultRunTimeout))
}

// waitForEnd watches the session until the command is over, a program wants
// input, or the time is up. Every verdict needs two equal views in a row.
func waitForEnd(ctx context.Context, id string, before look, receiver int, timeout time.Duration) (*mcp.CallToolResult, any, error) {
	started := time.Now()
	last, changed := before, started
	for {
		select {
		case <-ctx.Done():
			return failResult(newFailure(codeInterrupted, "context cancelled while waiting for command"))
		case <-time.After(pollInterval):
		}
		now, err := lookAt(ctx, id)
		if err != nil {
			if requireSession(ctx, id) != nil && ctx.Err() == nil {
				return textResult(fmt.Sprintf("[%s] the session's shell ended, so the session is closed.", id))
			}
			return failResult(err)
		}
		still := now == last
		if !still {
			last, changed = now, time.Now()
		}
		if verdict, prompt := judge(before, now, receiver, now.foreground(), still, time.Since(changed)); verdict != "" {
			return runResult(ctx, id, before, prompt, verdict)
		}
		if time.Since(started) >= timeout {
			return runResult(ctx, id, before, "", fmt.Sprintf(
				"still running after %s (no exit yet). Use term_wait/term_keys to interact or term_read to poll. Partial output:", timeout))
		}
	}
}

// judge decides from two views what became of the typed text: "" means that it is
// still at work. The second value is the prompt that ends the output, if any.
func judge(before, now look, receiver, foreground int, still bool, quiet time.Duration) (verdict, prompt string) {
	if !still {
		return "", ""
	}
	// The shell has read everything typed and prompts again: this is certain.
	// Its prompt is drawn after the report, and after all output of the command.
	drawn := now.prompt != "" && strings.HasSuffix(now.cursor, now.prompt)
	if now.prompts > before.prompts && !now.typed && (drawn || foreground == now.shell && quiet >= restWindow) {
		if !drawn {
			now.prompt = ""
		}
		return fmt.Sprintf("completed (exit=%d)", now.exit), now.prompt
	}

	reports := before.prompts > 0 && receiver == now.shell
	asked := foreground == receiver
	switch {
	case asked && !reports && now.row != before.row && now.cursor != "" && now.cursor == before.cursor:
		return fmt.Sprintf("%s is at its prompt again (it does not report an exit status)", now.program), now.cursor
	case now.cursor != "" && (quiet >= askWindow || asked && quiet >= restWindow):
		return fmt.Sprintf("%s seems to wait for input: nothing new for %s and the cursor stands behind text. "+
			"Answer with term_keys, or go on waiting with term_wait. Output so far:", now.program, quiet.Round(time.Second)), ""
	case asked && before.cursor == "" && now.cursor == "" && quiet >= askWindow:
		return fmt.Sprintf("typed into %s, which shows no prompt, so its end cannot be seen: nothing new for %s. "+
			"Go on watching with term_wait or term_read. Output so far:", now.program, quiet.Round(time.Second)), ""
	}
	return "", ""
}

// runResult reports the verdict with everything the session showed since the
// command was typed, from the line it was typed on.
func runResult(ctx context.Context, id string, before look, prompt, verdict string) (*mcp.CallToolResult, any, error) {
	now, err := lookAt(ctx, id)
	if err != nil {
		return failResult(err)
	}
	pane, err := capturePane(ctx, id, strconv.Itoa(before.row-now.history), false)
	if err != nil {
		return failResult(err)
	}
	if !strings.HasPrefix(pane, before.cursor) {
		// The line is gone: the command cleared the screen or outran the scrollback.
		if pane, err = capturePane(ctx, id, wholeScrollback, false); err != nil {
			return failResult(err)
		}
	}
	pane = strings.TrimSuffix(strings.TrimRight(pane, "\n"), prompt)
	return textResult(fmt.Sprintf("[%s] %s\n%s", id, verdict, capString(strings.TrimRight(pane, "\n"))))
}
