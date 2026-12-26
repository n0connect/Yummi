package knowledge

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
	"github.com/n0connect/yummi/shared/secrets"
)

// secrets.go removes credentials from a command before it is kept as a tactic.
// The option or key stays, so that the technique can still be used. Where it is
// unclear whether a value is a secret, it is removed, and where a secret cannot
// be told apart, the command is not kept at all.

const secretPlaceholder = "<SECRET>"

// credentialNames mark the name of an assignment or of a JSON key as that of a
// credential.
const credentialNames = secrets.Names + `|pass|pwd|pw|key|auth|hash|cred|session|sig|user|login`

var (
	quoteMark      = regexp.MustCompile(`['"]`)
	assignmentWord = regexp.MustCompile(`^[A-Za-z_]\w*=`)
	// secretAssignment is NAME=value, --name=value, a query or a form field
	// whose name says that the value is a credential.
	secretAssignment = regexp.MustCompile(`(?i)([\w.\-\[\]]*(?:` + credentialNames + `)[\w.\-\[\]]*=)([^&]+)`)
	secretJSONKey    = threatscan.JSONKey(credentialNames)
	secretHeader     = threatscan.HeaderName(secrets.Names + `|[\w-]*(?:token|api-?key|secret|auth|session|password)[\w-]*`)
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
	state, done := scrubState{hidden: hidden}, 0
	for _, w := range words {
		replacement, ok := state.replace(w, command[w.start:w.end])
		if !ok {
			return "", false
		}
		out.WriteString(command[done:w.start])
		out.WriteString(replacement)
		done = w.end
	}
	out.WriteString(command[done:])
	return out.String(), true
}

// scrubState is what the words so far tell about the next one.
type scrubState struct {
	hidden map[int]bool // credentials by their place, see positionalSecrets
	tool   string
	next   expected
}

// replace returns what stands for the word, which is raw in the command.
func (s *scrubState) replace(w commandWord, raw string) (string, bool) {
	if w.first {
		s.tool, s.next = "", nothing
	}
	operator, value, isHereString := hereString(raw)
	switch {
	case s.hidden[w.start]:
		s.next = nothing
		return mask(w, raw), true
	case isHereString:
		s.next = nothing
		if value == "" {
			s.next = oneSecret
			return raw, true
		}
		return operator + secretPlaceholder, true
	case s.next != nothing && !strings.HasPrefix(raw, "-"):
		return s.optionArgument(w, raw), true
	}
	s.next = nothing
	replacement, ok := scrubWord(s.tool, w, raw)
	s.follow(w)
	return replacement, ok
}

// optionArgument replaces a word that an option announced as a credential.
func (s *scrubState) optionArgument(w commandWord, raw string) string {
	public := s.next == accountName && slices.Contains(publicAccounts, w.text)
	if s.next != secretList {
		s.next = nothing
	}
	if public {
		return raw
	}
	return mask(w, raw)
}

// follow takes from a word which tool runs and what comes after it.
func (s *scrubState) follow(w commandWord) {
	switch {
	case s.tool == "" && !assignmentWord.MatchString(w.text):
		s.tool = path.Base(w.text)
	case strings.HasPrefix(w.text, "-"):
		s.next = optionValue(s.tool, w.text)
	case s.tool == "redis-cli" && strings.EqualFold(w.text, "auth"):
		s.next = secretList
	case slices.Contains(wrappers, s.tool) && !assignmentWord.MatchString(w.text) && w.text != "" && (w.text[0] < '0' || w.text[0] > '9'):
		s.tool = path.Base(w.text)
	}
}

func mask(w commandWord, raw string) string {
	if isPlaceholder(w.text) {
		return raw
	}
	return secretPlaceholder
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

// scrubNested scrubs the command that a word may hold. A quote in such text may
// be mere data, as in an injection payload. Text that cannot be split is
// therefore kept when no credential shows, neither with its quotes taken as
// spaces nor without them: /p:'x' shows its value only without.
func scrubNested(text string) (string, bool) {
	if _, ok := commandWords(text); ok {
		return scrubSecrets(text)
	}
	for _, instead := range []string{" ", ""} {
		reading := quoteMark.ReplaceAllString(text, instead)
		if clean, ok := scrubSecrets(reading); !ok || clean != reading {
			return "", false
		}
	}
	return text, true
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
		if clean, ok = scrubNested(clean); !ok {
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
	clean = secrets.Shapes.ReplaceAllString(clean, secretPlaceholder)
	clean = longHex.ReplaceAllString(clean, secretPlaceholder)
	return windowsOption.ReplaceAllString(clean, "${1}"+secretPlaceholder), true
}
