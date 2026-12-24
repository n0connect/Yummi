package sandboxmcp

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestToolLogTakesLinesOver(t *testing.T) {
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	var out bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))

	log := &toolLog{container: "c"}
	for _, chunk := range []string{
		`{"level":"ERROR","msg":"tool call fai`, `led","code":"SB-RUN-003","error":"exit 1"}` + "\nplain text\n",
		strings.Repeat("x", maxPartialLine+10), // a line without an end
	} {
		if n, err := log.Write([]byte(chunk)); n != len(chunk) || err != nil {
			t.Fatalf("Write = %d, %v", n, err)
		}
	}
	text := out.String()
	for _, want := range []string{"sandbox tools: tool call failed", "code=SB-RUN-003", "line=\"plain text\"", "level=WARN"} {
		if !strings.Contains(text, want) {
			t.Errorf("log lacks %q:\n%.400s", want, text)
		}
	}
	if strings.Contains(text, "level=ERROR") {
		t.Error("the sandbox raised an error of the orchestrator")
	}
	if len(log.partial) >= maxPartialLine {
		t.Errorf("an endless line keeps %d bytes in memory", len(log.partial))
	}
}
