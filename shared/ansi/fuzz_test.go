package ansi

import (
	"testing"
	"unicode/utf8"
)

// FuzzStrip feeds arbitrary (including invalid-UTF-8 / control-byte-laden)
// bytes — exactly what a hostile target can emit — through Strip and checks
// it never panics, never grows the string, stays valid UTF-8 when the input was,
// and is idempotent (a second pass removes nothing new). These are the
// properties the agent relies on when it sanitizes output before the prompt.
func FuzzStrip(f *testing.F) {
	for _, s := range []string{
		"plain text",
		"\x1b[31mred\x1b[0m",
		"\x1b]0;title\x07rest",
		"\x9b31mC1-csi",
		"\x1b", // lone ESC
		"\x1bP dcs no terminator",
		"\xff\xfe invalid utf8",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := Strip(s)
		if len(out) > len(s) {
			t.Fatalf("Strip grew the string: in=%d out=%d", len(s), len(out))
		}
		if utf8.ValidString(s) && !utf8.ValidString(out) {
			t.Fatalf("Strip turned valid UTF-8 into invalid UTF-8: %q -> %q", s, out)
		}
		if again := Strip(out); again != out {
			t.Fatalf("Strip not idempotent: %q -> %q -> %q", s, out, again)
		}
	})
}
