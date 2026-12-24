package console

import (
	"bytes"
	"strings"
	"testing"

	"github.com/n0connect/yummi/internal/apperr"
)

func TestErrorNamesTheCodeAndTheNextStep(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	var out bytes.Buffer
	Error(&out, "start", apperr.New(apperr.OrchestratorMissing, "not found\n[ SUCCESS ] forged\033[2J"))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "[ ERROR ] CLI-ORC-001  start: not found") {
		t.Fatalf("output = %q", out.String())
	}
	if !strings.Contains(lines[1], apperr.OrchestratorMissing.Hint()) {
		t.Fatalf("no next step in %q", lines[1])
	}
	if strings.ContainsRune(out.String(), '\033') {
		t.Fatal("an escape sequence of the message reached the terminal")
	}
}
