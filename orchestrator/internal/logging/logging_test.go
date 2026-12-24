package logging

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// setup installs the sink for one test and returns its output and buffer.
func setup(t *testing.T) (*bytes.Buffer, *Buffer) {
	t.Helper()
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	var out bytes.Buffer
	return &out, Setup(&out, slog.LevelInfo)
}

func lastLine(t *testing.T, out *bytes.Buffer) map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	var line map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &line); err != nil {
		t.Fatalf("not one JSON object per line: %v\n%s", err, out)
	}
	return line
}

func TestEveryErrorLineCarriesItsCode(t *testing.T) {
	out, buffer := setup(t)
	err := apperr.Wrap(apperr.StoreWrite, errors.New("disk full"), "save")
	slog.Warn("plain slog call", "error", err)
	if got := lastLine(t, out); got["code"] != apperr.StoreWrite.ID() || got["error"] != "save: disk full" {
		t.Fatalf("line = %v", got)
	}
	// An error value used to reach the LOGS tab as "{}".
	entries := buffer.Snapshot()
	if got := entries[len(entries)-1].Attrs["error"]; got != "save: disk full" {
		t.Fatalf("buffered error = %#v", got)
	}
	Failure("op", errors.New("foreign"))
	if got := lastLine(t, out); got["code"] != apperr.Unclassified.ID() || got["level"] != "ERROR" {
		t.Fatalf("line = %v", got)
	}
	before := out.Len()
	Failure("op", nil)
	if out.Len() != before {
		t.Fatal("no error, but a line")
	}
}

func TestSeverityDecidesTheLevel(t *testing.T) {
	out, _ := setup(t)
	for code, level := range map[*apperr.Code]string{
		apperr.TaskNotFound: "INFO", apperr.EmbeddingLost: "WARN", apperr.StoreRead: "ERROR",
	} {
		Failure("op", apperr.New(code, "x"))
		if got := lastLine(t, out)["level"]; got != level {
			t.Errorf("%s is logged as %v, want %s", code.ID(), got, level)
		}
	}
}

func TestSecretsAreHiddenByTheModule(t *testing.T) {
	out, buffer := setup(t)
	slog.Info("call", "api_key", "plain-value", "tokens", 512, "command",
		"curl -H 'Authorization: Bearer abcdefghijklmnop1234' sk-or-v1-0123456789abcdef",
		slog.Group("model", "secret", "nested-value"))
	recorded, err := json.Marshal(buffer.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	for _, sink := range []string{out.String(), string(recorded)} {
		for _, secret := range []string{"plain-value", "abcdefghijklmnop1234", "0123456789abcdef", "nested-value"} {
			if strings.Contains(sink, secret) {
				t.Errorf("%q reached a sink: %s", secret, sink)
			}
		}
		if !strings.Contains(sink, "512") {
			t.Error("a token count is not a secret")
		}
	}
}

func TestValuesAreBoundedAndCannotForgeALine(t *testing.T) {
	out, _ := setup(t)
	slog.Info("evil\n{\"level\":\"ERROR\"}", "output", strings.Repeat("ü", maxValueBytes))
	if lines := strings.Count(out.String(), "\n"); lines != 1 {
		t.Fatalf("one call wrote %d lines", lines)
	}
	value := lastLine(t, out)["output"].(string)
	if len(value) > maxValueBytes+64 || !strings.Contains(value, "bytes cut") || strings.ContainsRune(value, '\uFFFD') {
		t.Fatalf("value of %d bytes was cut badly", len(value))
	}
}

func TestWithAttrsStaysWithItsLogger(t *testing.T) {
	out, _ := setup(t)
	slog.With("task", "t1").Info("child")
	if lastLine(t, out)["task"] != "t1" {
		t.Fatal("the child lost its attribute")
	}
	slog.Info("parent")
	if _, leaked := lastLine(t, out)["task"]; leaked {
		t.Fatal("the attribute of one logger leaked into all others")
	}
}

func TestBufferKeepsTheLatestInOrder(t *testing.T) {
	_, buffer := setup(t)
	id, live := buffer.Subscribe()
	for i := range bufferSize + 3 {
		slog.Info("line", "n", i)
	}
	entries := buffer.Snapshot()
	if len(entries) != bufferSize || entries[0].Attrs["n"] != int64(3) || entries[bufferSize-1].Attrs["n"] != int64(bufferSize+2) {
		t.Fatalf("buffer of %d runs from %v to %v", len(entries), entries[0].Attrs["n"], entries[len(entries)-1].Attrs["n"])
	}
	if first := <-live; first.Attrs["n"] != int64(0) {
		t.Fatalf("subscriber starts at %v", first.Attrs["n"])
	}
	buffer.Unsubscribe(id)
	buffer.Unsubscribe(id) // twice is harmless
}
