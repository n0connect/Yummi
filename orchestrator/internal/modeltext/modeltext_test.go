package modeltext

import (
	"testing"
	"unicode/utf8"
)

// FuzzCut drives arbitrary strings and cut points through Cut
// and checks the security property the helper exists for: slicing tool output
// (attacker-influenced — the pentest target controls it) at the returned index
// must never split a multi-byte UTF-8 rune, regardless of how the caller picked
// n.
func FuzzCut(f *testing.F) {
	seeds := []struct {
		s string
		n int
	}{
		{"hello world", 5},
		{"héllo wörld", 3}, // multi-byte runes straddling likely cut points
		{"日本語のテスト", 4},     // 3-byte runes throughout
		{"🔥🔥🔥", 2},         // 4-byte runes (emoji)
		{"", 0},
		{"x", -1},
		{"x", 100},
		{string([]byte{0xff, 0xfe, 0x80}), 1}, // invalid UTF-8 input
	}
	for _, sd := range seeds {
		f.Add(sd.s, sd.n)
	}
	f.Fuzz(func(t *testing.T, s string, n int) {
		cut := Cut(s, n) // must never panic

		if cut < 0 || cut > len(s) {
			t.Fatalf("Cut(%q, %d) = %d out of bounds [0,%d]", s, n, cut, len(s))
		}
		// The defining property: s[:cut] and s[cut:] must each independently be
		// valid UTF-8 whenever s itself is valid UTF-8 — the cut point must land
		// on a rune boundary, never mid-sequence.
		if utf8.ValidString(s) {
			if !utf8.ValidString(s[:cut]) {
				t.Fatalf("Cut(%q, %d) = %d splits a rune in the head: %q", s, n, cut, s[:cut])
			}
			if !utf8.ValidString(s[cut:]) {
				t.Fatalf("Cut(%q, %d) = %d splits a rune in the tail: %q", s, n, cut, s[cut:])
			}
		}
	})
}

func TestCleanStripsControlTokensAndReasoning(t *testing.T) {
	in := "<think>private</think><|channel|>final <|constrain|>finish<|message|>the OS is Linux<think>never closed"
	if got := Clean(in); got != "final finishthe OS is Linux" {
		t.Fatalf("Clean = %q", got)
	}
}
