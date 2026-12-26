package knowledge

import (
	"slices"
	"strings"
)

// secrettools.go says which options of which tool carry a credential.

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

// toolLetters are the further short options that carry a credential for one tool.
var toolLetters = map[string]string{
	"redis-cli": "a", "onesixtyone": "c", "snmpget": "c", "snmpgetnext": "c",
	"snmpwalk": "c", "snmpbulkwalk": "c", "snmpset": "c", "snmptable": "c",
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
	case strings.Contains(toolLetters[tool], letter):
		return true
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
