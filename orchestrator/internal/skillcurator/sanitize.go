package skillcurator

import (
	"regexp"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/modeltext"
	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
	"github.com/n0connect/yummi/shared/ansi"
	"github.com/n0connect/yummi/shared/secrets"
)

const redacted = "<REDACTED>"

var (
	ipv4Pattern  = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	ipv6Pattern  = regexp.MustCompile(`(?i)\b(?:[0-9a-f]{1,4}:){2,7}[0-9a-f]{0,4}\b|(?i)::(?:[0-9a-f]{1,4}:){0,5}[0-9a-f]{1,4}\b`)
	urlPattern   = regexp.MustCompile(`(?i)\bhttps?://[^\s"']+`)
	emailPattern = regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`)
	// Bare internal or client hostnames (e.g. api.client.internal, dc01.corp.local,
	// app.acme-corp.com). Multi-label with a known corporate/public TLD so code
	// file names (main.go, config.yaml) are not scrubbed.
	hostnamePattern = regexp.MustCompile(`(?i)\b(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.){1,6}(?:internal|local|corp|lan|home|arpa|intranet|com|net|org|io|dev|app|cloud|gov|edu|mil|co|uk|de|fr|tr|eu|ai|sec|xyz|info|biz)\b`)
	// secretPattern leaves a placeholder alone, so that the quote behind it
	// stays. A quote that is left open takes the rest of the line.
	secretPattern    = regexp.MustCompile(`(?i)\b(` + secrets.Names + `)(\s*[:=]\s*)(?:<REDACTED>|"(?:\\.|[^"\\\n])*\\?"?|'[^'\n]*'?|[^\s,;"'][^\s,;]*)`)
	credentialHeader = threatscan.HeaderName(`(?:proxy-)?authorization|(?:set-)?cookie`)
	secretJSONKey    = threatscan.JSONKey(secrets.Names)
)

// SanitizeTrajectory removes engagement identifiers and credentials before a
// successful task is generalized into a reusable skill. Target-scrubbed
// tactics are retained; raw observations are bounded and hostile prompt text
// is dropped instead of being handed to the curator model.
func SanitizeTrajectory(in Trajectory) Trajectory {
	out := in
	out.Goal = sanitizeTrajectoryText(in.Goal, 1200)
	out.Summary = sanitizeTrajectoryText(in.Summary, 2400)
	out.Observations = make([]string, 0, min(len(in.Observations), 20))
	for _, observation := range in.Observations {
		if len(out.Observations) == 20 {
			break
		}
		clean := sanitizeTrajectoryText(observation, 1000)
		if clean != "" {
			out.Observations = append(out.Observations, clean)
		}
	}
	// Tactics originate in knowledge.Store after target scrubbing and remain
	// the preferred reusable signal. Bound notes/tags defensively anyway.
	out.Tactics = append([]knowledge.Tactic(nil), in.Tactics...)
	for i := range out.Tactics {
		out.Tactics[i].Note = sanitizeTrajectoryText(out.Tactics[i].Note, 500)
		if len(out.Tactics[i].ContextTags) > 16 {
			out.Tactics[i].ContextTags = out.Tactics[i].ContextTags[:16]
		}
	}
	return out
}

func sanitizeTrajectoryText(text string, maxRunes int) string {
	text = ansi.Strip(strings.TrimSpace(text))
	text = urlPattern.ReplaceAllString(text, "<TARGET_URL>")
	text = emailPattern.ReplaceAllString(text, "<EMAIL>")
	text = ipv4Pattern.ReplaceAllString(text, "<TARGET_IP>")
	text = ipv6Pattern.ReplaceAllString(text, "<TARGET_IP>")
	text = hostnamePattern.ReplaceAllString(text, "<TARGET_HOST>")
	text = threatscan.RedactHeaders(credentialHeader, text, redacted)
	text, ok := threatscan.RedactJSON(secretJSONKey, text, redacted)
	if !ok {
		return ""
	}
	text = secretPattern.ReplaceAllString(text, "${1}${2}"+redacted)
	text = secrets.Shapes.ReplaceAllString(text, redacted)
	if threatscan.FirstThreatMessage(text, threatscan.ScopeStrict) != "" {
		return ""
	}
	return modeltext.Truncate(text, maxRunes, "…")
}
