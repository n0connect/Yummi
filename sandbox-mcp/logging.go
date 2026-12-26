package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/n0connect/yummi/shared/secrets"
)

// maxLoggedText bounds one logged value; tool output can be megabytes.
const maxLoggedText = 2 << 10

// setupLogging installs the program's only log sink: JSON lines on w. stdout is
// taken by the MCP protocol, so this is stderr, which the orchestrator reads and
// passes on to its own log. JSON escapes line breaks, so a value cannot forge a
// line.
func setupLogging(w io.Writer) {
	secret := os.Getenv("YUMMI_WEB_SEARCH_API_KEY")
	slog.SetDefault(slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			var text string
			switch value := a.Value.Any().(type) {
			case string:
				text = value
			case error:
				text = value.Error()
			default:
				return a
			}
			if secret != "" {
				text = strings.ReplaceAll(text, secret, "[redacted]")
			}
			text = secrets.Shapes.ReplaceAllString(text, "[redacted]")
			if len(text) > maxLoggedText {
				text = strings.ToValidUTF8(text[:maxLoggedText], "") + " …(cut)"
			}
			return slog.String(a.Key, text)
		},
	})))
}

// logFailure logs err under its code; nil is not logged.
func logFailure(operation string, err error, attrs ...any) {
	if err == nil {
		return
	}
	code := codeOf(err)
	level := slog.LevelWarn
	if code.quiet {
		level = slog.LevelInfo
	}
	slog.Log(context.Background(), level, operation, append([]any{"code", code.id, "error", err}, attrs...)...)
}
