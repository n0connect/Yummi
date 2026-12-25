// Package modeltext cleans and shortens text that a model wrote or is about to
// read. Every place that shows model-authored text to somebody uses Clean, so
// that one rule decides what stays private.
package modeltext

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	thinkBlock    = regexp.MustCompile(`(?is)<think\b[^>]*>.*?</think\s*>`)
	unclosedThink = regexp.MustCompile(`(?is)<think\b[^>]*>.*$`)
	// controlToken matches markers like <|channel|>. gpt-oss puts them into the
	// answer when its server fails to turn a tool call into a tool call.
	controlToken = regexp.MustCompile(`<\|[a-zA-Z0-9_]+\|>`)
	// actionTag matches a tool name in brackets on a line of its own, which is how
	// weaker models write an action that they fail to call.
	actionTag = regexp.MustCompile(`(?m)^[ \t]*\[(RUN_COMMAND|UPDATE_PLAN|FINISH|HANDOFF|REMEMBER|ASK_OPERATOR|SKILL_VIEW|MCP_TOOL|SEND_FULL|CONTINUE|ABORT|STOP_TASK)\][ \t]*$`)
)

// Clean removes what is not meant for a reader: the reasoning of thinking models,
// also when its block was never closed, raw control tokens and action tags.
func Clean(text string) string {
	text = thinkBlock.ReplaceAllString(text, "")
	text = unclosedThink.ReplaceAllString(text, "")
	text = controlToken.ReplaceAllString(text, "")
	text = actionTag.ReplaceAllString(text, "")
	return strings.TrimSpace(text)
}

// Visible writes out every character that a screen would hide or act on, such as an
// escape sequence or a change of the writing direction. What a person approves has to
// look like what runs.
func Visible(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r == '\n' || r == '\t' || unicode.IsPrint(r) {
			b.WriteRune(r)
			continue
		}
		quoted := strconv.QuoteRune(r)
		b.WriteString(quoted[1 : len(quoted)-1])
	}
	return b.String()
}

// Truncate cuts text to limit characters and puts mark behind the cut. Text that
// fits comes back unchanged.
func Truncate(text string, limit int, mark string) string {
	if len(text) <= limit {
		return text // no character is shorter than a byte
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:max(limit, 0)]) + mark
}

// Cut returns the largest index up to n at which text can be sliced without
// splitting a character. Tool output is untrusted, and half a character would
// corrupt every JSON document it lands in.
func Cut(text string, n int) int {
	if n >= len(text) {
		return len(text)
	}
	n = max(n, 0)
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return n
}
