package capped

import (
	"strings"
	"testing"
)

func TestBuffer(t *testing.T) {
	cases := []struct {
		name   string
		limit  int
		writes []string
		want   string
	}{
		{"fits", 10, []string{"hello", "world"}, "helloworld"},
		{"crosses the limit", 7, []string{"hello", "world", "!"}, "hellowo" + TruncationMark},
		{"no room at all", 0, []string{"x"}, TruncationMark},
		{"a negative limit is none", -5, []string{"x"}, TruncationMark},
		{"nothing written", 0, nil, ""},
	}
	for _, c := range cases {
		b := New(c.limit)
		for _, w := range c.writes {
			if n, err := b.Write([]byte(w)); n != len(w) || err != nil {
				t.Errorf("%s: Write = %d, %v; a program must never see a short write", c.name, n, err)
			}
		}
		if got := b.String(); got != c.want || b.Truncated() != strings.HasSuffix(c.want, TruncationMark) {
			t.Errorf("%s: %q (truncated %v), want %q", c.name, got, b.Truncated(), c.want)
		}
	}
}
