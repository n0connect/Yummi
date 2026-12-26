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
// unclear whether a value is a secret, it is removed.

const secretPlaceholder = "<SECRET>"

// commandWord is one word of a command line.
type commandWord struct {
	start, end int
	text       string // without its quotes and escapes
	quote      byte   // the quote around the whole word, or 0
	first      bool   // begins a simple command
}

// commandWords splits a command as a shell does, but reads "<" and ">" as part
// of a word, so that a placeholder stays one. ok is false when a quote is open.
func commandWords(command string) (words []commandWord, ok bool) {
	first := true
	for i := 0; i < len(command); {
		switch c := command[i]; {
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '\\' && i+1 < len(command) && command[i+1] == '\n':
			i += 2
		case c == ';' || c == '|' || c == '&' || c == '\n':
			first = true
			i++
		default:
			word, ok := readWord(command, i)
			if !ok {
				return words, false
			}
			word.first, first = first, false
			words = append(words, word)
			i = word.end
		}
	}
	return words, true
}

func readWord(command string, start int) (commandWord, bool) {
	var text strings.Builder
	var quote, around byte
	i := start
	for ; i < len(command); i++ {
		c := command[i]
		switch {
		case quote != 0 && c == quote:
			quote = 0
			if around != 0 && i+1 < len(command) && !strings.ContainsRune(" \t\r\n;|&", rune(command[i+1])) {
				around = 0 // the word goes on behind the quote
			}
		case c == '\\' && quote != '\'' && i+1 < len(command):
			i++
			text.WriteByte(command[i])
		case quote != 0:
			text.WriteByte(c)
		case c == '\'' || c == '"':
			quote = c
			if i == start {
				around = c
			}
		case c == '&' && i > start && command[i-1] == '>':
			text.WriteByte(c) // as in 2>&1
		case strings.IndexByte(" \t\r\n;|&", c) >= 0:
			return commandWord{start: start, end: i, text: text.String(), quote: around}, true
		default:
			text.WriteByte(c)
		}
	}
	return commandWord{start: start, end: i, text: text.String(), quote: around}, quote == 0
}

var (
	assignmentWord = regexp.MustCompile(`^[A-Za-z_]\w*=`)
	// secretAssignment is NAME=value, --name=value, a query or a form field
	// whose name says that the value is a credential.
	secretAssignment = regexp.MustCompile(`(?i)([\w.\-\[\]]*(?:` + threatscan.SecretNames +
		`|pass|pwd|pw|key|auth|hash|cred|session|sig|user|login)[\w.\-\[\]]*=)([^&]+)`)
	secretHeader = regexp.MustCompile(`(?i)((?:` + threatscan.SecretNames + `|[\w-]*(?:token|api-?key|secret|auth|session|password)[\w-]*):\s*)\S.*`)
	urlUserInfo  = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.\-]*://)[^/\s'"]+@`)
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

// harmlessLetters are the short options that carry no credential for a tool that
// uses them for ports or as plain flags.
var harmlessLetters = map[string]string{
	"nmap": "pP", "masscan": "pP", "rustscan": "pP", "naabu": "pP",
	"ssh": "pP", "scp": "pP", "sftp": "pP", "telnet": "pP",
	"nc": "pPuU", "ncat": "pPuU", "netcat": "pPuU",
	"mkdir": "p", "cp": "p", "install": "p", "find": "pPH", "grep": "pPuUH",
	"sort": "u", "uname": "p", "ss": "pu", "netstat": "pu", "journalctl": "u",
	"python": "uP", "python3": "uP",
}

var (
	// wrappers run the tool that their arguments name.
	wrappers = []string{"sudo", "doas", "proxychains", "proxychains4", "env", "nohup", "time", "stdbuf", "timeout", "xargs", "sshpass", "python", "python3"}
	// urlTools take a URL behind -u.
	urlTools = []string{"ffuf", "gobuster", "sqlmap", "feroxbuster", "dirsearch", "wfuzz", "nuclei", "httpx", "katana", "dalfox"}
	// headerTools take a header behind -H, which secretHeader judges.
	headerTools = []string{"curl", "wget", "ffuf", "gobuster", "sqlmap", "feroxbuster", "wfuzz", "nuclei", "httpx", "katana", "dalfox"}
	// listTools take several values behind one option.
	listTools = []string{"netexec", "nxc", "crackmapexec", "cme"}
	// publicAccounts are user names that tell nothing about an engagement.
	publicAccounts = []string{"root", "admin", "administrator"}
)

// expected is what the words behind an option are.
type expected int

const (
	nothing expected = iota
	oneSecret
	secretList
	accountName
)

// scrubSecrets replaces every credential it recognizes in command. Scrubbing
// twice changes nothing. ok is false when the command cannot be split.
func scrubSecrets(command string) (string, bool) {
	words, ok := commandWords(command)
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
		switch {
		case next != nothing && !strings.HasPrefix(raw, "-"):
			if !isPlaceholder(w.text) && (next != accountName || !slices.Contains(publicAccounts, w.text)) {
				replacement = secretPlaceholder
			}
			if next != secretList {
				next = nothing
			}
		default:
			next = nothing
			replacement = scrubWord(tool, w, raw)
			switch {
			case tool == "" && !assignmentWord.MatchString(w.text):
				tool = path.Base(w.text)
			case strings.HasPrefix(w.text, "-"):
				next = optionValue(tool, w.text)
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
func scrubWord(tool string, w commandWord, raw string) string {
	body := w.text
	if w.quote != 0 {
		body = raw[1 : len(raw)-1]
	}
	clean := body
	// A quoted word with spaces may be a command of its own, as behind bash -c.
	if w.quote != 0 && strings.ContainsAny(body, " \t\n") {
		if nested, ok := scrubSecrets(body); ok {
			clean = nested
		}
	}
	clean = urlUserInfo.ReplaceAllString(clean, "${1}"+secretPlaceholder+"@")
	clean = secretHeader.ReplaceAllString(clean, "${1}"+secretPlaceholder)
	clean = secretAssignment.ReplaceAllStringFunc(clean, func(found string) string {
		parts := secretAssignment.FindStringSubmatch(found)
		if isPlaceholder(parts[2]) {
			return found
		}
		return parts[1] + secretPlaceholder
	})
	clean = threatscan.TokenShapes.ReplaceAllString(clean, secretPlaceholder)
	clean = longHex.ReplaceAllString(clean, secretPlaceholder)
	clean = windowsOption.ReplaceAllString(clean, "${1}"+secretPlaceholder)
	clean = scrubLogin(tool, clean)
	clean = scrubAttached(tool, clean)
	switch {
	case clean == body:
		return raw
	case w.quote != 0:
		return string(w.quote) + clean + string(w.quote)
	case strings.ContainsAny(clean, " \t\n"):
		return "'" + clean + "'"
	}
	return clean
}

// scrubLogin handles user:password@host, domain/user@host and, for the impacket
// scripts, domain/user:password on its own.
func scrubLogin(tool, word string) string {
	if strings.Contains(word, "://") || strings.HasPrefix(word, "-") {
		return word
	}
	if at := strings.LastIndexByte(word, '@'); at > 0 {
		if strings.ContainsAny(word[:at], ":/%") && !strings.HasPrefix(word, "/") {
			return secretPlaceholder + word[at:]
		}
		return word
	}
	impacket := strings.HasPrefix(tool, "impacket-") || strings.HasSuffix(tool, ".py")
	if impacket && strings.Contains(word, "/") && !strings.HasPrefix(word, "/") && !strings.HasPrefix(word, ".") {
		return secretPlaceholder
	}
	return word
}

// secretLetter reports whether the short option of tool carries a credential.
func secretLetter(tool, letter, attached string) bool {
	switch {
	case strings.Contains(harmlessLetters[tool], letter):
		return false
	case letter == "u" && slices.Contains(urlTools, tool):
		return false
	case letter == "H" && slices.Contains(headerTools, tool):
		return false
	case letter == "b":
		return tool == "curl" && attached == ""
	case letter == "w" || letter == "D":
		return strings.HasPrefix(tool, "ldap")
	}
	return strings.Contains("pPuUH", letter)
}

// scrubAttached handles a value joined to its option, as in mysql -pSecret.
func scrubAttached(tool, word string) string {
	option := shortOption.FindStringSubmatch(word)
	if option == nil || option[2] == "" || isPlaceholder(option[2]) || isSecretName(word) ||
		strings.Contains(word, "://") || !secretLetter(tool, option[1], option[2]) {
		return word
	}
	return "-" + option[1] + secretPlaceholder
}

// optionValue says what follows the option.
func optionValue(tool, option string) expected {
	letter := ""
	if short := shortOption.FindStringSubmatch(option); short != nil && short[2] == "" {
		letter = short[1]
	} else if bundle := curlBundle.FindStringSubmatch(option); bundle != nil && tool == "curl" {
		letter = bundle[1]
	}
	switch {
	case letter == "l" && (tool == "hydra" || tool == "medusa"):
		return accountName
	case isSecretName(option), letter != "" && secretLetter(tool, letter, ""):
		if slices.Contains(listTools, tool) {
			return secretList
		}
		return oneSecret
	}
	return nothing
}
