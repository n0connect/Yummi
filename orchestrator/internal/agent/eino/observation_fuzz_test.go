package eino

import (
	"testing"
	"unicode/utf8"
)

// Tool output is untrusted: whatever it holds, compressing it must neither panic nor
// split a character.
func FuzzCompressObservation(f *testing.F) {
	seeds := []string{
		"",
		"short",
		"日本語" + string(make([]byte, compressHeadBytes+compressTailBytes)),
		string(make([]byte, compressHeadBytes+compressTailBytes+1)),
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, output string) {
		out := compressObservation(output) // must never panic
		if utf8.ValidString(output) && !utf8.ValidString(out) {
			t.Fatalf("compressObservation produced invalid UTF-8 from valid input (len=%d)", len(output))
		}
	})
}
