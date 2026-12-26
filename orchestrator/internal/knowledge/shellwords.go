package knowledge

import "strings"

// shellwords.go reads and writes the words of a command line.

// commandWord is one word of a command line.
type commandWord struct {
	start, end int
	text       string // without its quotes and escapes
	quote      byte   // the quote around the whole word, or 0
	first      bool   // begins a simple command
	piped      bool   // begins a command that reads from a pipe
}

// commandWords splits a command as a shell does, but reads "<" and ">" as part
// of a word, so that a placeholder stays one. ok is false when a quote is open.
func commandWords(command string) (words []commandWord, ok bool) {
	first, piped := true, false
	for i := 0; i < len(command); {
		switch c := command[i]; {
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '\\' && i+1 < len(command) && command[i+1] == '\n':
			i += 2
		case c == '|' && i+1 < len(command) && command[i+1] == '|':
			first = true
			i += 2
		case c == ';' || c == '|' || c == '&' || c == '\n':
			first, piped = true, piped || c == '|'
			i++
		default:
			word, ok := readWord(command, i)
			if !ok {
				return words, false
			}
			word.first, first = first, false
			word.piped, piped = piped, false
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
		case c == '\\' && i+1 < len(command) &&
			(quote == 0 || quote == '"' && strings.IndexByte("$`\"\\\n", command[i+1]) >= 0):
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

// simpleCommands groups words into the simple commands that they form.
func simpleCommands(words []commandWord) [][]commandWord {
	var commands [][]commandWord
	for _, w := range words {
		if w.first || len(commands) == 0 {
			commands = append(commands, nil)
		}
		commands[len(commands)-1] = append(commands[len(commands)-1], w)
	}
	return commands
}

// quoteWord writes text as one word that readWord reads back unchanged. quote is
// the one the word had, or 0.
func quoteWord(text string, quote byte) string {
	switch {
	case quote == 0 && !strings.ContainsAny(text, " \t\r\n;|&'\"\\"):
		return text
	case quote != '"' && !strings.Contains(text, "'"):
		return "'" + text + "'"
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(text) + `"`
}
