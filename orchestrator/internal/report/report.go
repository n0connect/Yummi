package report

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
)

// ReportFormat specifies the target export template format.
type ReportFormat string

const (
	FormatHackerOne ReportFormat = "hackerone"
	FormatBugcrowd  ReportFormat = "bugcrowd"
	FormatExecutive ReportFormat = "executive"
	FormatJSON      ReportFormat = "json"
)

// ReportData aggregates all session intelligence needed for comprehensive reporting.
type ReportData struct {
	SessionID   string                        `json:"session_id"`
	GeneratedAt time.Time                     `json:"generated_at"`
	Targets     []knowledge.Target            `json:"targets"`
	Findings    []knowledge.Finding           `json:"findings"`
	Assets      []knowledge.AssetNode         `json:"assets"`
	Contexts    []knowledge.PersistentContext `json:"contexts"`
	ScopeRules  []knowledge.ScopeRule         `json:"scope_rules,omitempty"`
}

type severityCounts struct {
	Total, Verified, Unverified, Critical, High, Medium, Low, Info int
}

type findingView struct {
	Index       int
	Title       string
	Severity    string
	Verdict     string
	OracleKind  string
	CVSS        string
	CWE         string
	Priority    int
	Source      string
	Description string
	Evidence    string
	Mitigation  string
}

type assetView struct {
	Type       string
	Value      string
	Discovered string
}

type reportView struct {
	SessionID    string
	Date         string
	DateTime     string
	Targets      []knowledge.Target
	Assets       []assetView
	ScopeSection string
	Counts       severityCounts
	Findings     []findingView
}

var (
	hackerOneTmpl = template.Must(template.New("hackerone").Parse(`# Vulnerability Assessment & Bug Bounty Report

**Report Date:** {{.DateTime}}  
**Session Reference:** ` + "`{{.SessionID}}`" + `  

## 1. Scope & Target Assets

{{if not .Targets}}No explicit root targets declared.

{{else}}{{range .Targets}}- ` + "`{{.Value}}`" + ` (In Scope: {{.InScope}})
{{end}}
{{end}}{{.ScopeSection}}## 2. Executive Summary

During the security assessment, a total of **{{.Counts.Total}} findings** were identified across the target scope (**{{.Counts.Verified}} verified / operator-entered**, **{{.Counts.Unverified}} unverified candidates**):
- **Critical:** {{.Counts.Critical}}
- **High:** {{.Counts.High}}
- **Medium:** {{.Counts.Medium}}
- **Low:** {{.Counts.Low}}
- **Informational:** {{.Counts.Info}}

## 3. Detailed Findings & Steps to Reproduce

{{if not .Findings}}No vulnerability findings recorded during this session.

{{else}}{{range .Findings}}### 3.{{.Index}}. {{.Title}}

- **Verification Status:** ` + "`{{.Verdict}}`" + `{{if .OracleKind}} (` + "`{{.OracleKind}}`" + `){{end}}
- **Severity:** ` + "`{{.Severity}}`" + ` (CVSS v3.1: {{.CVSS}})
- **Weakness Classification:** {{.CWE}}
- **Discovery Source:** {{.Source}}

#### Description & Impact
{{if .Description}}{{.Description}}{{else}}Vulnerability identified during automated security workflow.{{end}}

#### Proof of Concept / Evidence
{{if .Evidence}}` + "```\n{{.Evidence}}\n```" + `{{else}}_Referenced in session execution traces._{{end}}

#### Remediation Recommendation
{{.Mitigation}}

---

{{end}}{{end}}`))

	bugcrowdTmpl = template.Must(template.New("bugcrowd").Parse(`# Bugcrowd VRT Security Submission Report

**Date:** {{.Date}} | **Session:** ` + "`{{.SessionID}}`" + `

## Targets Tested
{{range .Targets}}- ` + "`{{.Value}}`" + `
{{end}}
## Submissions

{{if not .Findings}}No vulnerability submissions recorded during this session.

{{else}}{{range .Findings}}### Finding #{{.Index}}: {{.Title}}
**Verification:** ` + "`{{.Verdict}}`" + `{{if .OracleKind}} (` + "`{{.OracleKind}}`" + `){{end}}  
**VRT Category:** {{.CWE}}  
**Priority:** P{{.Priority}} ({{.Severity}})  

**Description:**
{{.Description}}

{{if .Evidence}}**Evidence / Validation:**
` + "```\n{{.Evidence}}\n```" + `

{{end}}{{end}}{{end}}`))

	executiveTmpl = template.Must(template.New("executive").Parse(`# Yummi Pentest & Attack Surface Executive Report

> **Generated:** {{.DateTime}} | **Session ID:** ` + "`{{.SessionID}}`" + `

## 1. Scope and Attack Surface

- **Declared Targets:** {{len .Targets}}
- **Discovered Asset Nodes:** {{len .Assets}}

{{if .Assets}}### Discovered Asset Inventory

| Type | Asset Value | Discovered |
|---|---|---|
{{range .Assets}}| ` + "`{{.Type}}`" + ` | ` + "`{{.Value}}`" + ` | {{.Discovered}} |
{{end}}
{{end}}## 2. Findings Summary

| Severity | Count |
|---|---|
| Critical | {{.Counts.Critical}} |
| High | {{.Counts.High}} |
| Medium | {{.Counts.Medium}} |
| Low | {{.Counts.Low}} |
| Info | {{.Counts.Info}} |

## 3. Detailed Findings Matrix

{{if not .Findings}}No vulnerability findings recorded during this session.

{{else}}{{range .Findings}}### [{{.Severity}} | {{.Verdict}}] {{.Title}}

{{if .Description}}{{.Description}}

{{end}}{{if .Evidence}}**Authoritative Evidence Digest:**
` + "```\n{{.Evidence}}\n```" + `

{{end}}{{end}}{{end}}`))
)

// Generate formats the collected session intelligence into the desired report string.
func Generate(data ReportData, format ReportFormat) (string, string, error) {
	if format == FormatJSON {
		b, err := json.MarshalIndent(data, "", "  ")
		if err != nil {
			return "", "", apperr.Wrap(apperr.ReportFailed, err, "marshal json report")
		}
		return string(b), "application/json", nil
	}
	view := buildView(data)
	var tmpl *template.Template
	switch format {
	case FormatHackerOne:
		tmpl = hackerOneTmpl
	case FormatBugcrowd:
		tmpl = bugcrowdTmpl
	case FormatExecutive:
		tmpl = executiveTmpl
	default:
		tmpl = executiveTmpl
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, view); err != nil {
		return "", "", apperr.Wrap(apperr.ReportFailed, err, "render %s report", format)
	}
	return buf.String(), "text/markdown", nil
}

func buildView(d ReportData) reportView {
	crit, high, med, low, info := countSeverities(d.Findings)
	assets := make([]assetView, 0, len(d.Assets))
	for _, a := range d.Assets {
		assets = append(assets, assetView{
			Type:       string(a.Type),
			Value:      a.Value,
			Discovered: time.Unix(a.CreatedAt, 0).UTC().Format("15:04:05"),
		})
	}
	findings := make([]findingView, 0, len(d.Findings))
	verifiedCount, unverifiedCount := 0, 0
	for i, f := range d.Findings {
		cvss, cwe := estimateCVSSAndCWE(f.Severity, f.Title)
		verdictLabel := formatFindingVerdict(f.Verdict, f.Source)
		if isConfirmedVerdict(f.Verdict, f.Source) {
			verifiedCount++
		} else {
			unverifiedCount++
		}
		findings = append(findings, findingView{
			Index:       i + 1,
			Title:       f.Title,
			Severity:    strings.ToUpper(f.Severity),
			Verdict:     verdictLabel,
			OracleKind:  f.OracleKind,
			CVSS:        cvss,
			CWE:         cwe,
			Priority:    severityToPriority(f.Severity),
			Source:      f.Source,
			Description: f.Description,
			Evidence:    f.Evidence,
			Mitigation:  recommendMitigation(f.Title),
		})
	}
	return reportView{
		SessionID:    d.SessionID,
		Date:         d.GeneratedAt.UTC().Format("2006-01-02"),
		DateTime:     d.GeneratedAt.UTC().Format("2006-01-02 15:04:05 UTC"),
		Targets:      d.Targets,
		Assets:       assets,
		ScopeSection: scopeClassificationSection(d),
		Counts: severityCounts{
			Total:      len(d.Findings),
			Verified:   verifiedCount,
			Unverified: unverifiedCount,
			Critical:   crit,
			High:       high,
			Medium:     med,
			Low:        low,
			Info:       info,
		},
		Findings: findings,
	}
}

func isConfirmedVerdict(verdict, source string) bool {
	switch strings.ToLower(strings.TrimSpace(verdict)) {
	case "verified", "manual":
		return true
	case "":
		return strings.EqualFold(strings.TrimSpace(source), "manual")
	default:
		return false
	}
}

func formatFindingVerdict(verdict, source string) string {
	switch strings.ToLower(strings.TrimSpace(verdict)) {
	case "verified":
		return "VERIFIED"
	case "manual":
		return "OPERATOR-RECORDED"
	case "unsupported":
		return "UNSUPPORTED (FAILED COMMAND)"
	case "candidate":
		return "UNVERIFIED CANDIDATE"
	default:
		if strings.EqualFold(strings.TrimSpace(source), "manual") {
			return "OPERATOR-RECORDED"
		}
		return "UNVERIFIED CANDIDATE"
	}
}

func countSeverities(findings []knowledge.Finding) (crit, high, med, low, info int) {
	for _, f := range findings {
		switch strings.ToLower(f.Severity) {
		case "critical":
			crit++
		case "high":
			high++
		case "medium":
			med++
		case "low":
			low++
		default:
			info++
		}
	}
	return
}

func severityToPriority(sev string) int {
	switch strings.ToLower(sev) {
	case "critical":
		return 1
	case "high":
		return 2
	case "medium":
		return 3
	case "low":
		return 4
	default:
		return 5
	}
}

func scopeClassificationSection(d ReportData) string {
	var hosts []knowledge.AssetNode
	for _, a := range d.Assets {
		if a.Type == knowledge.AssetDomain || a.Type == knowledge.AssetSubdomain {
			hosts = append(hosts, a)
		}
	}
	if len(d.ScopeRules) == 0 && len(hosts) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("### Program Scope Classification\n\n")
	if len(d.ScopeRules) == 0 {
		sb.WriteString("_No program-scope rules were configured for this session — every discovered host below is shown as in-scope by default. Configure scope rules (`POST /sessions/{id}/scope-rules`) before relying on this section._\n\n")
	}
	if len(hosts) == 0 {
		sb.WriteString("_No domain/subdomain assets recorded for this session yet._\n\n")
		return sb.String()
	}
	sb.WriteString("| Host | In Scope | Reason |\n|---|---|---|\n")
	outOfScope := 0
	for _, h := range hosts {
		v := knowledge.ClassifyScope(d.ScopeRules, h.Value)
		if !v.InScope {
			outOfScope++
		}
		sb.WriteString("| `" + h.Value + "` | ")
		if v.InScope {
			sb.WriteString("true")
		} else {
			sb.WriteString("false")
		}
		sb.WriteString(" | " + v.Reason + " |\n")
	}
	sb.WriteString("\n")
	if outOfScope > 0 {
		sb.WriteString("**WARNING: ")
		sb.WriteString(strconv.Itoa(outOfScope))
		sb.WriteString(" discovered host(s) classify as OUT OF SCOPE. Verify any finding tied to them is excluded before submission.**\n\n")
	}
	return sb.String()
}

func estimateCVSSAndCWE(severity, title string) (string, string) {
	lower := strings.ToLower(title)
	cwe := "CWE-200: Exposure of Sensitive Information"
	switch {
	case strings.Contains(lower, "sqli") || strings.Contains(lower, "sql"):
		cwe = "CWE-89: SQL Injection"
	case strings.Contains(lower, "xss") || strings.Contains(lower, "script"):
		cwe = "CWE-79: Cross-Site Scripting"
	case strings.Contains(lower, "rce") || strings.Contains(lower, "command injection"):
		cwe = "CWE-78: OS Command Injection"
	case strings.Contains(lower, "ssrf"):
		cwe = "CWE-918: Server-Side Request Forgery"
	case strings.Contains(lower, "cors"):
		cwe = "CWE-942: Permissive CORS Policy"
	case strings.Contains(lower, "jwt") || strings.Contains(lower, "token"):
		cwe = "CWE-287: Improper Authentication"
	}
	switch strings.ToLower(severity) {
	case "critical":
		return "9.8 (CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H)", cwe
	case "high":
		return "8.1 (CVSS:3.1/AV:N/AC:L/PR:L/UI:N/S:U/C:H/I:H/A:N)", cwe
	case "medium":
		return "5.3 (CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:L/I:N/A:N)", cwe
	case "low":
		return "3.1 (CVSS:3.1/AV:N/AC:H/PR:N/UI:R/S:U/C:L/I:N/A:N)", cwe
	default:
		return "0.0 (Informational)", cwe
	}
}

func recommendMitigation(title string) string {
	lower := strings.ToLower(title)
	switch {
	case strings.Contains(lower, "sqli") || strings.Contains(lower, "sql"):
		return "Use parameterized prepared statements and ORM abstractions. Avoid direct string concatenation in queries."
	case strings.Contains(lower, "xss"):
		return "Apply contextual output encoding and implement a strict Content Security Policy (CSP)."
	case strings.Contains(lower, "ssrf"):
		return "Enforce strict allowlists for outbound network requests, restrict internal loopback access, and block AWS/cloud metadata IP ranges (169.254.169.254)."
	case strings.Contains(lower, "cors"):
		return "Avoid reflecting the Origin header dynamically with credentials enabled. Maintain a strict whitelist of trusted partner origins."
	case strings.Contains(lower, "jwt"):
		return "Enforce strict algorithm verification on the server, reject 'none' algorithm tokens, and store signing keys in a secure secret manager."
	default:
		return "Review application logic and apply defense-in-depth access controls and input validation."
	}
}
