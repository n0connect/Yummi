package conductor

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/modeltext"
)

// jsonArtifactPattern catches JSON key-value noise that qwen/llama models
// sometimes embed inside the command string instead of as separate JSON fields.
// Example: "nmap 127.0.0.1','rationale':'...','risk_level':'low'"
var jsonArtifactPattern = regexp.MustCompile(`['"]\s*,\s*['"]?(rationale|risk_level|requires_approval|target_tool|id|confidence)['"?\s]*:.*$`)

// sanitizeCommand removes JSON metadata that a model may accidentally embed
// inside the command string. It only unwraps a quote pair that surrounds the
// entire command; blindly trimming quote characters corrupts valid commands
// such as `echo "ready"` into an unterminated shell string.
func sanitizeCommand(cmd string) string {
	cmd = jsonArtifactPattern.ReplaceAllString(cmd, "")
	cmd = strings.TrimSpace(cmd)
	if len(cmd) >= 2 && ((cmd[0] == '"' && cmd[len(cmd)-1] == '"') || (cmd[0] == '\'' && cmd[len(cmd)-1] == '\'')) {
		cmd = strings.TrimSpace(cmd[1 : len(cmd)-1])
	}
	return cmd
}

// Validator enforces risk classification and approval gating for assistant
// proposals. It no longer makes scope decisions — gateway is the sole
// authority on whether a target is reachable.
type Validator struct{}

// NewValidator creates a Validator. Validator no longer makes scope
// decisions — gateway is the sole authority on whether a target is
// reachable. Validator now only classifies and gates on risk level.
func NewValidator() *Validator {
	return &Validator{}
}

// ValidateChatResponse normalizes proposals and classifies risk. It does not
// make scope decisions — gateway is the only component that knows whether a
// target is reachable; that's discovered at execution time
// (executor.RunScopedCommand), not here.
func (v *Validator) ValidateChatResponse(resp ChatResponse) ChatResponse {
	resp.Message = sanitizeVisibleModelText(resp.Message)
	resp.TaskGoal = sanitizeVisibleModelText(resp.TaskGoal)
	for i := range resp.Proposals {
		resp.Proposals[i].Rationale = sanitizeVisibleModelText(resp.Proposals[i].Rationale)
	}

	if v == nil || len(resp.Proposals) == 0 {
		return resp
	}

	validated := make([]Proposal, 0, len(resp.Proposals))
	warnings := append([]string{}, resp.Warnings...)

	for _, p := range resp.Proposals {
		cmd := sanitizeCommand(p.Command)
		if cmd == "" {
			warnings = append(warnings, "empty proposal command was dropped")
			continue
		}
		p.Command = cmd

		var notes []string
		p, notes = classify(p)
		warnings = append(warnings, notes...)
		validated = append(validated, p)
	}

	resp.Proposals = validated
	resp.Warnings = uniqStrings(warnings)

	if len(validated) == 0 {
		resp.Intent = "ask_clarification"
		if strings.TrimSpace(resp.Message) == "" {
			resp.Message = "No safe proposal could be prepared. Please share the desired action."
		}
		if resp.Confidence > 0.5 {
			resp.Confidence = 0.5
		}
	}

	return resp
}

// ValidateToolCall judges a call of a sandbox tool, which runs with inputs as they
// are. Command only tells a person about that call, so nothing is taken out of it,
// and a destructive input counts even when Command leaves it out.
func (v *Validator) ValidateToolCall(p Proposal, inputs []string) Proposal {
	p.Rationale = sanitizeVisibleModelText(p.Rationale)
	p.Command = modeltext.Visible(p.Command)
	p, _ = classify(p, inputs...)
	return p
}

// classify gives the proposal the risk it has at least, and says what the operator
// should be warned about. inputs are judged by the destructive floor only: they are
// arguments and no command lines.
func classify(p Proposal, inputs ...string) (Proposal, []string) {
	var warnings []string
	tool := firstToken(p.Command)
	p.RiskLevel = maxRisk(p.RiskLevel, classifyRisk(p.Command))
	for _, text := range append([]string{p.Command}, inputs...) {
		if risk, label := destructiveFloor(text); label != "" {
			p.RiskLevel = maxRisk(p.RiskLevel, risk)
			p.ForceApprovalReason = "destructive pattern detected: " + label
			warnings = append(warnings, fmt.Sprintf("forced approval — %s: %s", p.ForceApprovalReason, tool))
		}
	}
	p.RequiresApproval = requiresApproval(p.RiskLevel)
	if IsHighSeverity(p.RiskLevel) {
		warnings = append(warnings, fmt.Sprintf("%s-risk proposal requires explicit approval: %s", p.RiskLevel, tool))
	}
	return p, warnings
}

// maxVisibleModelText bounds one field, in characters.
const maxVisibleModelText = 16 * 1024

// sanitizeVisibleModelText is the final trust boundary for model-authored text
// that may reach an operator UI. Hidden reasoning and pathological unbounded
// fields stay server-side.
func sanitizeVisibleModelText(text string) string {
	return modeltext.Truncate(modeltext.Clean(text), maxVisibleModelText, "\n…")
}

func firstToken(cmd string) string {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(fields[0])
}

// simpleCommandPattern allowlists the structural shape of a single,
// unchained tool invocation: a bare command/path token, followed by
// whitespace-separated argument tokens. Each argument token is one or more
// concatenated fragments — a quoted string or an unquoted run of characters
// that have no meaning to a shell (letters, digits, and a fixed set of
// common flag/path/URL punctuation) — which is what lets ordinary partial
// quoting like cut -d':' -f1 or awk -F':' match: -d':' is the bareword
// fragment "-d" directly followed by the quoted fragment "':'", still one
// shell word with no unquoted shell metacharacter in it.
// Notably ABSENT from the unquoted charset: ; | & ` $ ( ) { } [ ] < > # \ and
// any whitespace other than plain space/tab — every one of those is
// shell-significant (chaining, substitution, redirection, backgrounding,
// globbing) and would change what actually executes inside the sandbox's
// `bash -lc`. A command line containing any of them outside quotes simply
// does not match this shape.
//
// Single- and double-quoted content are NOT equally inert, though, so they
// get different allowed-character sets: single quotes suppress every form of
// expansion in bash, so any byte except the quote char/backslash/CR/LF is
// genuinely inert data. Double quotes still let $VAR expansion and $()/
// backtick command substitution through — `echo "$(cat /etc/passwd)"` runs
// the embedded command — so the double-quoted branch additionally excludes
// `$` and backtick; a double-quoted fragment containing either doesn't match
// this shape and falls through to critical, same as if it were unquoted.
//
// This is a deliberate default-deny allowlist, not a list of forbidden
// characters: classifyRisk does not ask "does this command contain a bad
// character," it asks "does this command match the one shape we understand
// well enough to call low risk." Anything else — including command
// structures we didn't anticipate — falls through to critical.
var simpleCommandPattern = regexp.MustCompile(
	"^[A-Za-z0-9_./-]+(?:[ \t]+(?:\"[^\"$`\\\\\r\n]*\"|'[^'\\\\\r\n]*'|[A-Za-z0-9_.\\-/:=,@%+~?*]+)+)*[ \t]*$",
)

// classifyRisk returns a floor risk level based purely on structural command
// shape — no tool-specific flag knowledge. The model's own risk_level field
// is the primary source of truth; this function only provides a conservative
// safety floor: "low" is granted only to commands matching the simple,
// unchained shape above; a chained-but-all-local-file-processing shape (see
// isSafeLocalPipeline) is floored at "medium", never "low" — FuzzClassifyRisk
// asserts "low" never coincides with an unquoted shell metacharacter, and a
// pipeline necessarily contains one (&&/;/|) by definition, so "medium" is
// both the honest calibration (elevated structural complexity, but every
// named program individually vetted — not the simplest possible shape,
// not maximally dangerous either) and the one that doesn't fight that
// invariant. Everything else — including command structures this function
// doesn't recognize at all — is "critical" by default.
//
// Note for callers: in ask_permission mode, approval gating is mode-driven,
// not risk-driven (agent/eino/pipeline.go): every proposal there requires an operator click, whatever
// this function returns. The exception is a task whose operator switched on
// AutoApproveNonCritical. There "low" and "medium" run without a click, so
// calling a chain "medium" that can start another program skips the approval.
// Calling a harmless pipeline "critical" costs something too: noise that erodes
// trust in the badge for commands that are genuinely critical.
func classifyRisk(cmd string) string {
	if simpleCommandPattern.MatchString(cmd) {
		return "low"
	}
	if isSafeLocalPipeline(cmd) {
		return "medium"
	}
	return "critical"
}

func requiresApproval(risk string) bool {
	switch strings.ToLower(risk) {
	case "medium", "high", "critical":
		return true
	default:
		return false
	}
}

// IsHighSeverity reports whether the given risk label is high or critical.
// Exported: the agent's pipeline calls this to decide whether a task's per-task AutoApproveNonCritical toggle may
// skip the approval gate for a given proposal — "high"/"critical" always
// gate regardless of the toggle, matching this function's own definition of
// severe exactly rather than a second, potentially-diverging copy of it.
func IsHighSeverity(risk string) bool {
	switch strings.ToLower(strings.TrimSpace(risk)) {
	case "high", "critical":
		return true
	default:
		return false
	}
}

func maxRisk(a, b string) string {
	order := map[string]int{"low": 0, "medium": 1, "high": 2, "critical": 3}
	a = strings.ToLower(strings.TrimSpace(a))
	b = strings.ToLower(strings.TrimSpace(b))
	if order[b] > order[a] {
		return b
	}
	if _, ok := order[a]; ok {
		return a
	}
	return b
}

func uniqStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
