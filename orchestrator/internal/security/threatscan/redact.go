package threatscan

import (
	"regexp"
	"strings"
)

// redact.go removes the values of credential headers and JSON keys.

// HeaderName compiles the pattern that RedactHeaders takes. names is a pattern
// for the header names, without a group around it.
func HeaderName(names string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(["']?)(?:` + names + `):\s*`)
}

// RedactHeaders replaces the whole value of every header that name finds, with
// its scheme and all cookie pairs. The value ends with the line, or with the
// quote that opened in front of the name.
func RedactHeaders(name *regexp.Regexp, text, placeholder string) string {
	var out strings.Builder
	for {
		found := name.FindStringSubmatchIndex(text)
		if found == nil {
			return out.String() + text
		}
		out.WriteString(text[:found[1]])
		quote := text[found[2]:found[3]]
		text = text[found[1]:]
		if end := headerEnd(text, quote); end > 0 {
			out.WriteString(placeholder)
			text = text[end:]
		}
	}
}

func headerEnd(value, quote string) int {
	for i := 0; i < len(value); i++ {
		switch {
		case value[i] == '\r' || value[i] == '\n':
			return i
		case quote != "" && value[i] == quote[0] && (i == 0 || value[i-1] != '\\'):
			return i
		}
	}
	return len(value)
}

// JSONKey compiles the pattern that RedactJSON takes: a key, quoted or with
// escaped quotes, whose name holds one of names.
func JSONKey(names string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(\\*)"[\w.\-\[\]]*(?:` + names + `)[\w.\-\[\]]*\\*"\s*:\s*`)
}

var (
	jsonOpening = regexp.MustCompile(`^\\*"`)
	jsonNumber  = regexp.MustCompile(`^-?\d[\d.eE+-]*`)
	jsonLiteral = regexp.MustCompile(`^(?:true|false|null)\b`)
	standIn     = regexp.MustCompile(`^(?:<[A-Za-z_]+>)?$`)
)

// RedactJSON replaces the value of every key that key finds and keeps the shape
// of the JSON. ok is false for a value that cannot be removed reliably: an
// object, a list, an open string or a bare word.
func RedactJSON(key *regexp.Regexp, text, placeholder string) (string, bool) {
	var out strings.Builder
	for {
		found := key.FindStringSubmatchIndex(text)
		if found == nil {
			return out.String() + text, true
		}
		escape := text[found[2]:found[3]]
		out.WriteString(text[:found[1]])
		text = text[found[1]:]
		value, length, ok := redactJSONValue(text, escape, placeholder)
		if !ok {
			return "", false
		}
		out.WriteString(value)
		text = text[length:]
	}
}

// redactJSONValue returns what stands for the value at the start of text, and
// how much of text that value takes.
func redactJSONValue(text, escape, placeholder string) (string, int, bool) {
	if opening := jsonOpening.FindString(text); opening != "" {
		level := len(opening) - 1
		end := closingQuote(text, len(opening), level)
		if end < 0 {
			return "", 0, false
		}
		if standIn.MatchString(text[len(opening) : end-level]) {
			return text[:end+1], end + 1, true
		}
		return opening + placeholder + opening, end + 1, true
	}
	if number := jsonNumber.FindString(text); number != "" {
		return escape + `"` + placeholder + escape + `"`, len(number), true
	}
	return "", 0, text == "" || jsonLiteral.MatchString(text)
}

// closingQuote finds the quote that ends a string whose quotes have level
// backslashes in front of them. Quotes inside the string have more.
func closingQuote(text string, from, level int) int {
	backslashes := 0
	for i := from; i < len(text); i++ {
		switch text[i] {
		case '\\':
			backslashes++
			continue
		case '"':
			if backslashes%(2*level+2) == level {
				return i
			}
		}
		backslashes = 0
	}
	return -1
}
