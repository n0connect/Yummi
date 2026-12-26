package knowledge

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
)

// secrets.go removes credentials from a command before it is kept as a tactic.
// The option or key stays, so that the technique can still be used. Where it is
// unclear whether a value is a secret, it is removed, and where a secret cannot
// be told apart, the command is not kept at all.

const secretPlaceholder = "<SECRET>"

// credentialNames mark the name of an assignment or of a JSON key as that of a
// credential.
const credentialNames = threatscan.SecretNames + `|pass|pwd|pw|key|auth|hash|cred|session|sig|user|login`

var (
	assignmentWord = regexp.MustCompile(`^[A-Za-z_]\w*=`)
	// secretAssignment is NAME=value, --name=value, a query or a form field
	// whose name says that the value is a credential.
	secretAssignment = regexp.MustCompile(`(?i)([\w.\-\[\]]*(?:` + credentialNames + `)[\w.\-\[\]]*=)([^&]+)`)
	secretJSONKey    = threatscan.JSONKey(credentialNames)
	secretHeader     = threatscan.HeaderName(threatscan.SecretNames + `|[\w-]*(?:token|api-?key|secret|auth|session|password)[\w-]*`)
	urlUserInfo      = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.\-]*://)[^/\s'"]+@`)
	// longHex is an NTLM, SHA or similar hash.
	longHex = regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`)

	secretLongOption = regexp.MustCompile(`(?i)^--(user(?:name)?|proxy-user|login|pw|pwd|pass|passin|passout|key|aeskey|auth(?:-cred)?|cookie|hash(?:es)?|cred(?:ential)?s?|[\w-]*(?:password|passwd|secret|token|api-?key|credential)[\w-]*)$`)
	// dashOption is the same with one dash. It names whole words only and minds
	// their case, so that -pPassword1 stays a password joined to -p.
	dashOption    = regexp.MustCompile(`^-(user(?:name)?|pw|pwd|pass(?:word|wd)?|passin|passout|key|aesKey|auth|token|secret|api-?key|hash(?:es)?)$`)
	shortOption   = regexp.MustCompile(`^-([A-Za-z])(.*)$`)
	curlBundle    = regexp.MustCompile(`^-[A-Za-z]+([uHb])$`)
	windowsOption = regexp.MustCompile(`(?i)^(/(?:u|p|pth|user|password):).+`)
)

// scrubSecrets replaces every credential it recognizes in command. Scrubbing
// twice changes nothing. ok is false when the command cannot be split, or holds
// a credential that cannot be removed reliably.
func scrubSecrets(command string) (string, bool) {
	words, ok := commandWords(command)
	if !ok {
		return "", false
	}
	hidden, ok := positionalSecrets(words)
	if !ok {
		return "", false
	}
	var out strings.Builder
	var tool string
	next, done := nothing, 0
	for _, w := range words {
		if w.first {
			tool, next = "", nothing
		}
		raw := command[w.start:w.end]
		replacement := raw
		operator, value, isHereString := hereString(raw)
		switch {
		case hidden[w.start]:
			next = nothing
			if !isPlaceholder(w.text) {
				replacement = secretPlaceholder
			}
		case isHereString:
			next = nothing
			if value == "" {
				next = oneSecret
			} else {
				replacement = operator + secretPlaceholder
			}
		case next != nothing && !strings.HasPrefix(raw, "-"):
			if !isPlaceholder(w.text) && (next != accountName || !slices.Contains(publicAccounts, w.text)) {
				replacement = secretPlaceholder
			}
			if next != secretList {
				next = nothing
			}
		default:
			next = nothing
			if replacement, ok = scrubWord(tool, w, raw); !ok {
				return "", false
			}
			switch {
			case tool == "" && !assignmentWord.MatchString(w.text):
				tool = path.Base(w.text)
			case strings.HasPrefix(w.text, "-"):
				next = optionValue(tool, w.text)
			case tool == "redis-cli" && strings.EqualFold(w.text, "auth"):
				next = secretList
			case slices.Contains(wrappers, tool) && !assignmentWord.MatchString(w.text) && w.text != "" && (w.text[0] < '0' || w.text[0] > '9'):
				tool = path.Base(w.text)
			}
		}
		out.WriteString(command[done:w.start])
		out.WriteString(replacement)
		done = w.end
	}
	out.WriteString(command[done:])
	return out.String(), true
}

// isPlaceholder reports that a value is a stand-in already. One that is not ours
// stays too, so that hasForeignPlaceholder still sees it.
func isPlaceholder(text string) bool {
	return text != "" && placeholderToken.FindString(text) == text
}

func isSecretName(option string) bool {
	return secretLongOption.MatchString(option) || dashOption.MatchString(option)
}

// scrubWord removes what one word itself holds, and returns raw when that is
// nothing.
func scrubWord(tool string, w commandWord, raw string) (string, bool) {
	clean, ok := scrubText(w.text)
	if !ok {
		return "", false
	}
	clean = scrubLogin(tool, clean)
	clean = scrubAttached(tool, clean)
	if clean == w.text {
		return raw, true
	}
	return quoteWord(clean, w.quote), true
}

// scrubText removes the credentials that show in any text, whatever the tool.
func scrubText(text string) (string, bool) {
	clean, ok := threatscan.RedactJSON(secretJSONKey, text, secretPlaceholder)
	if !ok {
		return "", false
	}
	clean = threatscan.RedactHeaders(secretHeader, clean, secretPlaceholder)
	// Text with spaces may be a command of its own, as behind bash -c.
	if strings.ContainsAny(clean, " \t\n") {
		if clean, ok = scrubSecrets(clean); !ok {
			return "", false
		}
	}
	clean = urlUserInfo.ReplaceAllString(clean, "${1}"+secretPlaceholder+"@")
	clean = secretAssignment.ReplaceAllStringFunc(clean, func(found string) string {
		parts := secretAssignment.FindStringSubmatch(found)
		if isPlaceholder(parts[2]) {
			return found
		}
		return parts[1] + secretPlaceholder
	})
	clean = threatscan.TokenShapes.ReplaceAllString(clean, secretPlaceholder)
	clean = longHex.ReplaceAllString(clean, secretPlaceholder)
	return windowsOption.ReplaceAllString(clean, "${1}"+secretPlaceholder), true
}
