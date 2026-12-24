package sandboxmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"sync"
)

// maxPartialLine bounds a line that never ends; the sandbox is not trusted to
// send complete ones.
const maxPartialLine = 16 << 10

// toolLog takes the log of the tool server inside the sandbox (JSON lines on its
// stderr) over into this program's log, where the LOGS tab shows it.
type toolLog struct {
	container string
	mu        sync.Mutex
	partial   []byte
}

// Write implements io.Writer. It never fails: losing a log line must not end the
// connection to the tools.
func (l *toolLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.partial = append(l.partial, p...)
	for {
		end := bytes.IndexByte(l.partial, '\n')
		if end < 0 && len(l.partial) < maxPartialLine {
			return len(p), nil
		}
		if end < 0 {
			end = len(l.partial)
		}
		l.emit(bytes.TrimSpace(l.partial[:end]))
		l.partial = append(l.partial[:0], l.partial[min(end+1, len(l.partial)):]...)
	}
}

func (l *toolLog) emit(line []byte) {
	if len(line) == 0 {
		return
	}
	var entry struct {
		Level slog.Level `json:"level"`
		Msg   string     `json:"msg"`
		Code  string     `json:"code"`
		Error string     `json:"error"`
	}
	if json.Unmarshal(line, &entry) != nil || entry.Msg == "" {
		// Not one of ours, e.g. the docker CLI itself. Shown as it came.
		slog.Info("sandbox tools", "container", l.container, "line", string(line))
		return
	}
	level := min(entry.Level, slog.LevelWarn) // the sandbox cannot raise an error of the orchestrator
	slog.Log(context.Background(), level, "sandbox tools: "+entry.Msg, "container", l.container, "code", entry.Code, "error", entry.Error)
}
