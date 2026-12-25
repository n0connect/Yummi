package eino

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestCountEnumeratedParts(t *testing.T) {
	cases := []struct {
		goal string
		want int
	}{
		// The exact live-failing goal.
		{"Uc sey yap: 1) diskte /var altinda en buyuk 3 dosyayi bul, 2) kac tane CPU cekirdegi oldugunu soyle, 3) sandbox'ta hangi kullanicilar var listele.", 3},
		{"1. do X 2. do Y", 2},
		{"do these: 1) alpha 2) beta 3) gamma 4) delta", 4},
		// Single free-form instruction — must NOT fire.
		{"find the largest file under /var", 0},
		{"list running processes", 0},
		// Numbers that are not enumeration markers — must NOT fire.
		{"check python 3.14 and top 3 files", 0},
		{"scan ports 1 through 3", 0},
		// A lone "1." is not a multi-part enumeration.
		{"step 1. do the thing", 0},
		// Non-consecutive / not starting at 1 — must NOT fire.
		{"see item 2) and item 5)", 0},
	}
	for _, c := range cases {
		if got := countEnumeratedParts(c.goal); got != c.want {
			t.Errorf("CountEnumeratedParts(%q) = %d, want %d", c.goal, got, c.want)
		}
	}
}

func TestAuditGoalParts_ParsesMultiLineResponse(t *testing.T) {
	llm := scriptedOllama(t, "check what OS is running\nlist the open ports")
	parts := auditGoalParts(context.Background(), llm, "check the OS and list open ports")
	if len(parts) != 2 {
		t.Fatalf("parts = %v, want 2 entries", parts)
	}
	if parts[0] != "check what OS is running" || parts[1] != "list the open ports" {
		t.Fatalf("parts = %v, unexpected content", parts)
	}
}

func TestAuditGoalParts_SingleLineReturnsNil(t *testing.T) {
	llm := scriptedOllama(t, "scan 10.0.0.1 for open ports")
	parts := auditGoalParts(context.Background(), llm, "scan 10.0.0.1 for open ports")
	if parts != nil {
		t.Fatalf("parts = %v, want nil for a single-intent goal", parts)
	}
}

func TestAuditGoalParts_StripsBulletsAndNumberMarkers(t *testing.T) {
	llm := scriptedOllama(t, "1. check the OS\n2) list open ports")
	parts := auditGoalParts(context.Background(), llm, "check the OS and list open ports")
	if len(parts) != 2 {
		t.Fatalf("parts = %v, want 2 entries", parts)
	}
	if parts[0] != "check the OS" || parts[1] != "list open ports" {
		t.Fatalf("parts = %v, markers/bullets not stripped cleanly", parts)
	}
}

func TestAuditGoalParts_TooManyLinesReturnsNil(t *testing.T) {
	var lines []string
	for i := range 12 {
		lines = append(lines, fmt.Sprintf("part %d", i))
	}
	llm := scriptedOllama(t, strings.Join(lines, "\n"))
	parts := auditGoalParts(context.Background(), llm, "do a lot of things")
	if parts != nil {
		t.Fatalf("parts = %v, want nil for pathological line count", parts)
	}
}

func TestAuditGoalParts_NilLLMReturnsNil(t *testing.T) {
	if parts := auditGoalParts(context.Background(), nil, "scan the host"); parts != nil {
		t.Fatalf("parts = %v, want nil with no LLM configured", parts)
	}
}

func TestLikelyMultiPart(t *testing.T) {
	cases := []struct {
		goal string
		want bool
	}{
		{"check the OS and list open ports", true},
		{"X'i tara ve Y'yi kontrol et", true},
		{"scan the host, then check the banner", true},
		{"scan the host; also check the banner", true},
		{"recon", false},
		{"go", false},
		{"delegate to two specialists", false},
		{"scan 10.0.0.1 for open ports", false},
	}
	for _, c := range cases {
		if got := likelyMultiPart(c.goal); got != c.want {
			t.Errorf("LikelyMultiPart(%q) = %v, want %v", c.goal, got, c.want)
		}
	}
}
