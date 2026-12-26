package threatscan

import (
	"strings"
	"testing"
)

func TestStripANSIColorsAndCursor(t *testing.T) {
	// SGR color codes + cursor move, as nmap/gobuster emit.
	in := "\x1b[1;32mPORT\x1b[0m   STATE\x1b[2K\x1b[1G open"
	got := StripANSI(in)
	want := "PORT   STATE open"
	if got != want {
		t.Fatalf("StripANSI()=%q want %q", got, want)
	}
}

func TestStripANSIOscTitle(t *testing.T) {
	// OSC window-title set, BEL-terminated.
	in := "\x1b]0;malicious title\x07real output"
	if got := StripANSI(in); got != "real output" {
		t.Fatalf("OSC not stripped: %q", got)
	}
	// OSC ST-terminated (ESC \).
	in2 := "\x1b]2;t\x1b\\after"
	if got := StripANSI(in2); got != "after" {
		t.Fatalf("ST-terminated OSC not stripped: %q", got)
	}
}

func TestStripANSICleanFastPath(t *testing.T) {
	clean := "22/tcp open ssh\n80/tcp open http"
	if got := StripANSI(clean); got != clean {
		t.Fatalf("clean text must pass through unchanged, got %q", got)
	}
	if StripANSI("") != "" {
		t.Fatal("empty input must return empty")
	}
}

func TestStripANSILoneC1(t *testing.T) {
	// A UTF-8-encoded 8-bit C1 control (U+009B = CSI) should be removed. Note:
	// a *raw* invalid 0x9B byte cannot be safely touched (it decodes to U+FFFD
	// and stripping arbitrary 0x80-0x9F bytes would corrupt valid multibyte
	// UTF-8) — modern tools emit the 7-bit ESC forms anyway.
	in := "a" + string(rune(0x9b)) + "31mb"
	if got := StripANSI(in); got != "ab" {
		t.Fatalf("8-bit CSI not stripped: %q", got)
	}
}

// StripANSI must not disturb legitimate content that merely contains brackets or
// percent signs (no ESC byte → fast path, untouched).
func TestStripANSIPreservesBenignBrackets(t *testing.T) {
	in := "found [admin] at /admin?x=1 (100%)"
	if got := StripANSI(in); got != in {
		t.Fatalf("benign brackets altered: %q", got)
	}
}

func TestKeepOnlySGR(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "preserves basic, 256-color, truecolor, and colon SGR",
			in:   "\x1b[1;32mOK\x1b[0m \x1b[38;5;208mwarn\x1b[m \x1b[38:2:255:0:0mred\x1b[0m",
			want: "\x1b[1;32mOK\x1b[0m \x1b[38;5;208mwarn\x1b[m \x1b[38:2:255:0:0mred\x1b[0m",
		},
		{
			name: "strips OSC title BEL and ST and OSC 8 hyperlinks",
			in:   "\x1b]0;evil title\x07\x1b]2;st title\x1b\\\x1b]8;;https://evil.invalid\x07click\x1b]8;;\x07",
			want: "click",
		},
		{
			name: "strips cursor motion, screen clear, private modes, and DSR",
			in:   "\x1b[2J\x1b[10;20H\x1b[3A\x1b[?25l\x1b[6nhello",
			want: "hello",
		},
		{
			name: "strips DCS and APC strings",
			in:   "\x1bP+q544e\x1b\\\x1b_Gpayload\x1b\\body",
			want: "body",
		},
		{
			name: "strips truncated and half escape sequences",
			in:   "a\x1b[31b\x1b]0;unterminated\nnext\x1b[?25\x1b",
			want: "a\nnext",
		},
		{
			name: "drops truncated CSI at EOF without leaving raw ESC",
			in:   "tail\x1b[38;5;196",
			want: "tail",
		},
		{
			name: "prevents nested escape smuggling",
			in:   "\x1b[\x1b]0;title\x072J\x1b[31\x1b]0;x\x07m",
			want: "2Jm",
		},
		{
			name: "strips 8-bit C1 CSI and OSC",
			in:   "x" + string(rune(0x9b)) + "31my" + string(rune(0x9d)) + "0;title\x07z",
			want: "xyz",
		},
		{
			name: "preserves UTF-8 text unchanged",
			in:   "\x1b[36mTarama bitti: şğüöçıİ\x1b[0m",
			want: "\x1b[36mTarama bitti: şğüöçıİ\x1b[0m",
		},
		{
			name: "strips SGR 8 conceal standalone, zero-padded, combined, and subparam forms",
			in:   "\x1b[8mhidden\x1b[0m \x1b[08mpad\x1b[0m \x1b[1;8;31mcombo\x1b[0m \x1b[8;32mlead\x1b[0m \x1b[33;8mtail\x1b[0m \x1b[1;8:1;34msub\x1b[0m",
			want: "hidden\x1b[0m pad\x1b[0m \x1b[1;31mcombo\x1b[0m \x1b[32mlead\x1b[0m \x1b[33mtail\x1b[0m \x1b[1;34msub\x1b[0m",
		},
		{
			name: "preserves color index 8 inside 256-color and truecolor SGR while stripping separate SGR 8",
			in:   "\x1b[38;5;8mgray\x1b[0m \x1b[48;2;8;16;24mbg\x1b[0m \x1b[38;5;8;8mboth\x1b[0m \x1b[38:5:8mcolon\x1b[0m",
			want: "\x1b[38;5;8mgray\x1b[0m \x1b[48;2;8;16;24mbg\x1b[0m \x1b[38;5;8mboth\x1b[0m \x1b[38:5:8mcolon\x1b[0m",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := KeepOnlySGR(tc.in)
			if got != tc.want {
				t.Fatalf("KeepOnlySGR(%q) = %q, want %q", tc.in, got, tc.want)
			}
			// Security invariant: stripping SGR from the result must leave zero ESC or C1 runes.
			plain := StripANSI(got)
			if strings.ContainsRune(plain, 0x1b) {
				t.Fatalf("raw ESC remained after StripANSI(KeepOnlySGR(%q)): %q", tc.in, plain)
			}
			for _, r := range plain {
				if r >= 0x80 && r <= 0x9f {
					t.Fatalf("C1 rune %U remained after StripANSI(KeepOnlySGR(%q)): %q", r, tc.in, plain)
				}
			}
		})
	}
}
