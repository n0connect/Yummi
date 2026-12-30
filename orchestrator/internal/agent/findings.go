package agent

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/modeltext"
	"github.com/n0connect/yummi/orchestrator/internal/scope"
	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
	"github.com/n0connect/yummi/shared/ansi"
)

// findings.go holds the evidence rule: the model may claim a finding, but only
// the server decides whether it is verified, by looking for the quoted evidence
// in what the tools of the run really returned.

// FindingClaim is one discovery the way the model reports it.
type FindingClaim struct {
	Title       string `json:"title" jsonschema_description:"The fact in one line, with its port, version or path"`
	Severity    string `json:"severity,omitempty" jsonschema_description:"info, low, medium, high, or critical"`
	Description string `json:"description,omitempty" jsonschema_description:"What it means for the target"`
	Evidence    string `json:"evidence,omitempty" jsonschema_description:"The line of tool output that proves it, copied word for word"`
}

// Evidence is one tool output of the run, as the model saw it.
type Evidence struct {
	Command string
	Output  string
	// Failed: the command itself did not succeed.
	Failed bool
}

// FindingVerdict is how far the server could confirm one finding. It is not
// called Verdict, because gate.go uses that word for the operator's decision.
type FindingVerdict string

const (
	// VerdictCandidate is the honest default: nothing was quoted, or the quote is
	// not in any output. The second case is an abstention and no red flag: the
	// model may have paraphrased, so a missed quote does not disprove the claim.
	VerdictCandidate FindingVerdict = "candidate"
	// VerdictVerified: the quote stands in the output of a command that succeeded.
	VerdictVerified FindingVerdict = "verified"
	// VerdictUnsupported: the quote stands only in the output of commands that
	// failed. The citation itself has a problem, which is more than "not found".
	VerdictUnsupported FindingVerdict = "unsupported"
)

// OracleKind names what earned a Verified verdict.
type OracleKind string

const (
	// OracleToolEvidence: the quote is a literal part of a tool's output.
	OracleToolEvidence OracleKind = "tool_evidence"
	// OracleActivePoC: the output shows a reproduced status, header or payload.
	OracleActivePoC OracleKind = "active_poc"
	// OracleDOMExecution: the output shows script running in the page.
	OracleDOMExecution OracleKind = "dom_execution"
	// OracleOOBInteraction: an out-of-band DNS or HTTP callback.
	OracleOOBInteraction OracleKind = "oob_interaction"
	// OracleDifferential: a difference in response or timing, as in blind SQLi.
	OracleDifferential OracleKind = "differential"
)

// FindingRecord is the stored form of one finding: the claim and the verdict.
// Task.Findings stays the flat list of titles.
type FindingRecord struct {
	Title      string         `json:"title"`
	Verdict    FindingVerdict `json:"verdict"`
	OracleKind OracleKind     `json:"oracle_kind,omitempty"`
	Evidence   string         `json:"evidence,omitempty"`
	// Command produced the evidence.
	Command string `json:"command,omitempty"`
	// StepID is the plan step that tasks of older releases cited instead.
	StepID string `json:"step_id,omitempty"`
	// Reason explains every verdict but Verified.
	Reason string `json:"reason,omitempty"`
}

const (
	// minEvidence keeps a quote like "80" from matching some output by accident.
	minEvidence = 6
	// maxFindingTitle bounds the title of a finding that came as plain text.
	maxFindingTitle = 120
	// defaultSeverity is that of a finding whose model named none.
	defaultSeverity = "info"
)

// knownSeverity allows the five severities and drops what the model wrote behind one.
// The field goes into later prompts, so free text has no place in it.
var knownSeverity = regexp.MustCompile(`^(info|low|medium|high|critical)\b`)

// CleanClaims makes the claims fit to be shown and stored, and drops the empty
// ones. The other functions here expect claims that went through it.
func CleanClaims(claims []FindingClaim) []FindingClaim {
	out := make([]FindingClaim, 0, len(claims))
	for _, c := range claims {
		// ANSI goes first: an escape sequence must not split a phrase the threat
		// scan looks for.
		for _, field := range []*string{&c.Title, &c.Severity, &c.Description, &c.Evidence} {
			*field = modeltext.Clean(ansi.Strip(*field))
		}
		if c.Title == "" {
			c.Title = c.Description
		}
		if c.Title == "" {
			continue
		}
		c.Severity = cmp.Or(knownSeverity.FindString(strings.ToLower(c.Severity)), defaultSeverity)
		out = append(out, c)
	}
	return out
}

// JudgeFindings gives every claim its verdict from what the tools returned.
func JudgeFindings(claims []FindingClaim, evidence []Evidence) []FindingRecord {
	records := make([]FindingRecord, 0, len(claims))
	for _, c := range claims {
		records = append(records, judge(c, evidence))
	}
	return records
}

func judge(c FindingClaim, evidence []Evidence) FindingRecord {
	rec := FindingRecord{Title: c.Title, Evidence: c.Evidence, Verdict: VerdictCandidate}
	quote := normalizeQuote(c.Evidence)
	switch {
	case quote == "":
		rec.Reason = "no evidence was quoted for this finding"
		return rec
	case len([]rune(quote)) < minEvidence:
		rec.Reason = "the quoted evidence is too short to point at one output"
		return rec
	}
	failed := ""
	for _, e := range evidence {
		if !strings.Contains(normalizeQuote(e.Output), quote) {
			continue
		}
		if e.Failed {
			failed = e.Command
			continue
		}
		rec.Verdict, rec.Command = VerdictVerified, e.Command
		rec.OracleKind = classifyOracle(e.Command, c.Evidence, e.Output)
		return rec
	}
	if failed != "" {
		rec.Verdict, rec.Command = VerdictUnsupported, failed
		rec.Reason = fmt.Sprintf("the evidence appears only in the output of a command that failed: %s", failed)
		return rec
	}
	rec.Reason = "could not confirm: the quoted evidence is not in any tool output of this run"
	return rec
}

// normalizeQuote makes two quotes of the same text equal: case, the quotation
// marks around it and the width of the gaps between columns do not count.
func normalizeQuote(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.Trim(s, "\"'` \t\r\n")), " "))
}

var scriptExecution = []*regexp.Regexp{
	regexp.MustCompile(`(?i)<script[^>]*>[^<]*alert\([^)]*\)`),
	regexp.MustCompile(`(?i)<img[^>]+src=[^>]+onerror\s*=`),
	regexp.MustCompile(`(?i)<svg[^>]+onload\s*=`),
	regexp.MustCompile(`(?i)javascript:\s*alert\(`),
	regexp.MustCompile(`(?i)prompt\(|confirm\(`),
	regexp.MustCompile(`(?i)\bdialog\s*\(\s*alert`),
}

var activePoCProof = regexp.MustCompile(`(?i)(uid=\d+\(|root:x:0:0:|flag\{|user_flag\{|root_flag\{|sqlmap identified|\[vulnerable\]|vulnerable to)`)

// classifyOracle names the kind of proof behind a verified finding based on
// the actual tool command and observed evidence — never by guessing from words
// in the model's self-authored finding title.
func classifyOracle(command, evidence, output string) OracleKind {
	cmdLow := strings.ToLower(strings.TrimSpace(command))
	isBrowserTool := strings.HasPrefix(cmdLow, "browser_eval") ||
		strings.HasPrefix(cmdLow, "browser_logs") ||
		strings.HasPrefix(cmdLow, "browser_interact") ||
		strings.HasPrefix(cmdLow, "browser_open")
	if isBrowserTool {
		for _, pattern := range scriptExecution {
			if pattern.MatchString(evidence) || pattern.MatchString(output) {
				return OracleDOMExecution
			}
		}
	}
	if activePoCProof.MatchString(evidence) {
		return OracleActivePoC
	}
	return OracleToolEvidence
}

// RecordFindings writes a task's findings to the knowledge store; without a store
// it does nothing.
//
// A finding is the model's summary of output that the target controls, and it is
// put into later prompts of the session. That is the same way in for an injected
// instruction as a note, so a finding that trips the threat scan is not stored.
func RecordFindings(ctx context.Context, ks *knowledge.Store, sessionID, taskID string, claims []FindingClaim) {
	RecordJudgedFindings(ctx, ks, sessionID, taskID, "agent", claims, nil)
}

// RecordJudgedFindings writes judged findings with their server-verified verdict,
// oracle kind, and true author origin ("agent" or "subagent"). Findings judged
// VerdictUnsupported (citing only failed commands) are not stored in memory.
func RecordJudgedFindings(ctx context.Context, ks *knowledge.Store, sessionID, taskID, source string, claims []FindingClaim, judged []FindingRecord) {
	if ks == nil {
		return
	}
	if source == "" {
		source = "agent"
	}
	byTitle := make(map[string]FindingRecord, len(judged))
	for _, r := range judged {
		byTitle[strings.ToLower(strings.TrimSpace(r.Title))] = r
	}
	for i, c := range claims {
		var rec FindingRecord
		hasRec := false
		if i < len(judged) && strings.EqualFold(strings.TrimSpace(judged[i].Title), strings.TrimSpace(c.Title)) {
			rec, hasRec = judged[i], true
		} else if r, ok := byTitle[strings.ToLower(strings.TrimSpace(c.Title))]; ok {
			rec, hasRec = r, true
		}
		if hasRec && rec.Verdict == VerdictUnsupported {
			slog.Info("agent: skipping unsupported finding from session memory", "task", taskID, "title", c.Title)
			continue
		}
		if msg := threatscan.FirstThreatMessage(c.Severity+"\n"+c.Title+"\n"+c.Description+"\n"+c.Evidence, threatscan.ScopeContext); msg != "" {
			slog.Warn("agent: finding blocked by threat scan", "task", taskID, "reason", msg)
			continue
		}
		title := c.Title[:modeltext.Cut(c.Title, maxFindingTitle)]
		if c.Description == "" && title != c.Title {
			c.Description = c.Title
		}
		verdict := string(VerdictCandidate)
		oracleKind := ""
		if hasRec {
			verdict = string(rec.Verdict)
			oracleKind = string(rec.OracleKind)
		}
		if err := ks.RecordFinding(ctx, knowledge.Finding{
			SessionID: sessionID, TaskID: taskID, Severity: c.Severity, Target: claimTarget(c, rec.Command),
			Title: title, Description: c.Description, Evidence: c.Evidence,
			Source: source, Verdict: verdict, OracleKind: oracleKind,
		}); err != nil {
			slog.Warn("agent: record finding failed", "task", taskID, "error", err)
		}
	}
}

// claimTarget returns the host a claim is about, or "" when nothing names one. When it
// cannot be narrowed down it returns all the hosts, so that the claim stays apart from
// those about others and is never taken for a finding on one of them.
//
// The model writes the title and the description, and may refer to other sites there.
// So a name counts first when the proving command was run against it, and an address
// at any time; the rest of the text comes last.
func claimTarget(c FindingClaim, command string) string {
	named, ran := scope.HostsInText(c.Title+"\n"+c.Description), scope.Hosts(command)
	var both, addresses []string
	for _, host := range named {
		if slices.Contains(ran, host) {
			both = append(both, host)
		}
		if _, err := netip.ParseAddr(host); err == nil {
			addresses = append(addresses, host)
		}
	}
	for _, hosts := range [][]string{both, addresses, ran, scope.HostsInText(c.Evidence), named} {
		if len(hosts) > 0 {
			slices.Sort(hosts)
			return strings.Join(hosts, " ")
		}
	}
	return ""
}
