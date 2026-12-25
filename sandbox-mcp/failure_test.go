package main

import (
	"bytes"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"testing"
)

func TestFailureCodesAreUnique(t *testing.T) {
	shape := regexp.MustCompile(`^SB-[A-Z]{3}-\d{3}$`)
	seen := map[string]bool{}
	for _, code := range failureCodes {
		if !shape.MatchString(code.id) || seen[code.id] {
			t.Errorf("malformed or duplicate id %q", code.id)
		}
		seen[code.id] = true
	}
}

func TestFailResultNamesTheOrigin(t *testing.T) {
	err := wrapFailure(codeToolFailed, newFailure(codeToolMissing, "nmap not found"), "scan")
	result, _, callErr := failResult(err)
	if text := contentText(t, result, callErr); !result.IsError || text != "scan: nmap not found (SB-RUN-002)" {
		t.Fatalf("result = %q", text)
	}
	if codeOf(errors.New("foreign")) != codeUnclassified {
		t.Fatal("a foreign error has no code of its own")
	}
}

func TestLogHidesTheSearchKeyAndCannotBeForged(t *testing.T) {
	t.Setenv("YUMMI_WEB_SEARCH_API_KEY", "key-that-must-not-leak")
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	var out bytes.Buffer
	setupLogging(&out)
	logFailure("call\n{\"level\":\"ERROR\"}", errors.New("provider said key-that-must-not-leak"), "output", strings.Repeat("ü", maxLoggedText))
	if strings.Contains(out.String(), "must-not-leak") {
		t.Fatal("the key reached the log")
	}
	if lines := strings.Count(out.String(), "\n"); lines != 1 {
		t.Fatalf("one failure wrote %d lines", lines)
	}
	if out.Len() > 2*maxLoggedText {
		t.Fatalf("a logged value was not bounded: %d bytes", out.Len())
	}
}
