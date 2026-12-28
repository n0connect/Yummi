package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
	"github.com/n0connect/yummi/shared/ansi"
)

// agent_terminals.go: a watch-only view of the terminals the AGENT opens in
// the sandbox (term_open/term_run/...). The operator can read them; the
// operator can never type into or drive them. Control over what RUNS in a
// session stays entirely with the agent.
//
// Write-enforcement for that lives in one place: agentTerminalCall accepts
// only the two read verbs below. term_run, term_keys, term_wait and
// term_open are deliberately NOT reachable from this file, so an operator
// request can never type into a session or start a new one.
//
// term_close is the one deliberate, narrow exception: an operator may end a
// session outright (the UI gates this behind an explicit two-click confirm,
// mirroring SessionRail's delete pattern), because killing a tmux session the
// agent is no longer using is a cleanup action, not a way to steer what the
// agent does inside it. It is dispatched through its own dedicated handler
// below, never through agentTerminalCall/allowedAgentTerminalVerb, so that
// chokepoint's read-only guarantee for term_list/term_read stays exactly as
// strict as the tests assert.

// agentTerminalCaller is the orchestrator's sandbox MCP client. Only
// CallTool is used.
type agentTerminalCaller interface {
	CallTool(ctx context.Context, tool string, args map[string]any) (*mcp.CallToolResult, error)
}

var (
	agentTerminalReadVerbs = map[string]bool{"term_list": true, "term_read": true}
	agentTerminalIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	// Internal term_run framing lines emitted by sandbox-mcp/terminal.go to
	// delimit command output and exit codes. Stripped from the operator watch
	// view so the pane shows the real session instead of internal plumbing.
	// Only a shell prompt may precede the printf: a line with any other text
	// stays visible, or a command could be hidden by appending the marker.
	agentSentinelLinePattern = regexp.MustCompile(
		`^(?:__YUMMI_BEG_[0-9a-f]{16}__|__YUMMI_END_[0-9a-f]{16}__-?\d+__|(?:(?:└─)?[$#] )?printf '(?:__YUMMI_BEG_[0-9a-f]{16}__\\n|\\n__YUMMI_END_[0-9a-f]{16}__%d__\\n)'(?: "\$\?")?)$`,
	)
	// The first line of Kali's two-line prompt, with nothing else on it.
	kaliPromptTopPattern = regexp.MustCompile(`^┌──\([^()]*\)-\[[^\[\]]*\]$`)
)

const (
	agentTerminalDefaultLines = 200
	agentTerminalMaxLines     = 1000
)

// allowedAgentTerminalVerb reports whether a tool may be called from the
// operator-facing terminal view.
func allowedAgentTerminalVerb(tool string) bool {
	return agentTerminalReadVerbs[tool]
}

// agentTerminalCallResult is the single chokepoint for every read made by this
// view. A non-read verb is refused before any MCP traffic.
func agentTerminalCallResult(ctx context.Context, c agentTerminalCaller, tool string, args map[string]any) (*mcp.CallToolResult, string, error) {
	if !allowedAgentTerminalVerb(tool) {
		return nil, "", apperr.New(apperr.TerminalFailed, "terminal view is read-only: %q is not permitted", tool)
	}
	return callTerminalTool(ctx, c, tool, args)
}

// callTerminalTool runs one terminal tool and returns its text. A tool reports
// its own failure inside the result (IsError), not as a Go error, so every call
// of this view goes through here. It checks no verb: only
// agentTerminalCallResult and HandleCloseAgentTerminal may call it.
func callTerminalTool(ctx context.Context, c agentTerminalCaller, tool string, args map[string]any) (*mcp.CallToolResult, string, error) {
	if c == nil {
		return nil, "", apperr.New(apperr.TerminalUnavailable, "sandbox terminal client not configured")
	}
	res, err := c.CallTool(ctx, tool, args)
	if err != nil {
		return nil, "", err
	}
	var b strings.Builder
	for _, content := range res.Content {
		if tc, ok := content.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	if res.IsError {
		return nil, "", apperr.Wrap(apperr.TerminalFailed, errors.New(strings.TrimSpace(b.String())), "sandbox terminal")
	}
	return res, b.String(), nil
}

// agentTerminalCall is the text-returning convenience wrapper over
// agentTerminalCallResult.
func agentTerminalCall(ctx context.Context, c agentTerminalCaller, tool string, args map[string]any) (string, error) {
	_, text, err := agentTerminalCallResult(ctx, c, tool, args)
	return text, err
}

// decodeStructuredTermList reads MCP structuredContent from term_list when
// present so labels/timestamps with whitespace never suffer whitespace splitting.
func decodeStructuredTermList(res *mcp.CallToolResult) ([]AgentTerminal, bool) {
	if res == nil || res.StructuredContent == nil {
		return nil, false
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		return nil, false
	}
	var payload struct {
		Terminals []AgentTerminal `json:"terminals"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Terminals == nil {
		return nil, false
	}
	return payload.Terminals, true
}

// AgentTerminal is one open agent-owned session as the UI shows it.
type AgentTerminal struct {
	ID      string `json:"id"`
	Label   string `json:"label,omitempty"`
	Windows string `json:"windows"`
	Size    string `json:"size"`
	Created string `json:"created"`
}

// parseTermList turns term_list's text rows back into structured entries.
// Row shape (sandbox-mcp/terminal.go): id  Nw  WxH  created  [label=...].
// The "no open sessions" text yields an empty list.
func parseTermList(out string) []AgentTerminal {
	terms := []AgentTerminal{} // never nil: the UI reads .length on this
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || strings.HasPrefix(line, "no open") {
			continue
		}
		term := AgentTerminal{ID: fields[0], Windows: fields[1], Size: fields[2], Created: strings.Join(fields[3:], " ")}
		if n := len(fields); n > 4 && strings.HasPrefix(fields[n-1], "label=") {
			term.Label = strings.TrimPrefix(fields[n-1], "label=")
			term.Created = strings.Join(fields[3:n-1], " ")
		}
		terms = append(terms, term)
	}
	return terms
}

// HandleListAgentTerminals lists the agent's open terminals.
func HandleListAgentTerminals(c agentTerminalCaller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		res, out, err := agentTerminalCallResult(r.Context(), c, "term_list", map[string]any{})
		if err != nil {
			writeError(w, apperr.TerminalFailed, err)
			return
		}
		terms, ok := decodeStructuredTermList(res)
		if !ok {
			terms = parseTermList(out)
		}
		writeJSON(w, http.StatusOK, map[string]any{"terminals": terms})
	}
}

// stripAgentSentinels hides sandbox-mcp's internal __YUMMI_BEG / __YUMMI_END
// wrapper commands and markers from the operator watch view, along with the
// orphaned top half of Kali's two-line prompt that preceded a sentinel printf.
func stripAgentSentinels(display string) string {
	if !strings.Contains(display, "__YUMMI_") {
		return display
	}
	lines := strings.Split(display, "\n")
	kept := make([]string, 0, len(lines))
	stripped := false
	for _, line := range lines {
		plain := strings.TrimSpace(ansi.Strip(line))
		if agentSentinelLinePattern.MatchString(plain) {
			// Drop the orphaned first line of Kali's two-line PS1 ("┌──(...)")
			// when it immediately preceded a sentinel printf command.
			if len(kept) > 0 && kaliPromptTopPattern.MatchString(strings.TrimSpace(ansi.Strip(kept[len(kept)-1]))) {
				kept = kept[:len(kept)-1]
			}
			stripped = true
			continue
		}
		if stripped && plain == "" {
			continue
		}
		stripped = false
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

// formatAgentTerminalRead prepares raw tmux output for the operator view:
// display keeps only safe SGR styling (no OSC, cursor moves, or conceal) and
// hides internal term_run sentinels, while threat scanning runs on the full
// raw ANSI-stripped text so nothing can hide inside a stripped line.
func formatAgentTerminalRead(raw string) (display, flagReason string) {
	clean := ansi.Strip(raw)
	flagReason = threatscan.FirstThreatMessage(clean, threatscan.ScopeAll)
	display = stripAgentSentinels(ansi.KeepStyles(raw))
	return display, flagReason
}

// HandleReadAgentTerminal returns the tail of one agent terminal's screen.
// Requests color escapes from tmux (color=true) solely for this operator view;
// display output keeps only safe SGR sequences and threat scanning runs on
// fully ANSI-stripped text so split injections cannot evade it.
func HandleReadAgentTerminal(c agentTerminalCaller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if !agentTerminalIDPattern.MatchString(id) {
			writeError(w, apperr.TerminalIDInvalid, nil)
			return
		}
		lines := agentTerminalDefaultLines
		if q := r.URL.Query().Get("lines"); q != "" {
			n, err := strconv.Atoi(q)
			if err != nil || n < 1 {
				writeError(w, apperr.LimitInvalid, nil)
				return
			}
			if n > agentTerminalMaxLines {
				n = agentTerminalMaxLines
			}
			lines = n
		}
		out, err := agentTerminalCall(r.Context(), c, "term_read", map[string]any{"id": id, "lines": lines, "color": true})
		if err != nil {
			writeError(w, apperr.TerminalFailed, err)
			return
		}
		display, flag := formatAgentTerminalRead(out)
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "output": display, "flagged": flag != "", "flag_reason": flag})
	}
}

// HandleCloseAgentTerminal ends one agent-owned sandbox terminal session on
// explicit operator request. See the package doc above: this is the single
// sanctioned write from this view, dispatched directly (never through the
// read-only agentTerminalCall chokepoint) and limited to exactly term_close
// on one ID the regex below already validates.
func HandleCloseAgentTerminal(c agentTerminalCaller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if !agentTerminalIDPattern.MatchString(id) {
			writeError(w, apperr.TerminalIDInvalid, nil)
			return
		}
		if _, _, err := callTerminalTool(r.Context(), c, "term_close", map[string]any{"id": id}); err != nil {
			writeError(w, apperr.TerminalFailed, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "closed": true})
	}
}
