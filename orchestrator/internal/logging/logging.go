// Package logging is the orchestrator's log module: one sink, set up once.
//
// Everything is written with log/slog; Setup makes this package's handler the
// default, so every line passes through it. The handler, not the caller, adds the
// error code, hides secrets and bounds long values. Lines are JSON on stdout
// (Docker rotates them, see docker-compose.yml), which escapes line breaks and
// control characters: a value cannot forge a line.
package logging

import (
	"context"
	"io"
	"log/slog"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// Setup installs the sink and returns the buffer that the LOGS tab reads.
func Setup(w io.Writer, level slog.Level) *Buffer {
	buffer := newBuffer()
	base := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})
	slog.SetDefault(slog.New(&handler{next: base, buffer: buffer}))
	return buffer
}

// Failure logs err under its code, as loudly as the code's severity asks for.
// operation says what was attempted.
func Failure(operation string, err error, attrs ...any) {
	if err == nil {
		return
	}
	slog.Log(context.Background(), levelOf(apperr.CodeOf(err)), operation, append([]any{"error", err}, attrs...)...)
}

// Refusal logs a request that was turned down for a reason that is not an error.
func Refusal(operation string, code *apperr.Code, attrs ...any) {
	slog.Log(context.Background(), levelOf(code), operation, append([]any{codeKey, code.ID()}, attrs...)...)
}

func levelOf(code *apperr.Code) slog.Level {
	switch code.Severity() {
	case apperr.Refused:
		return slog.LevelInfo
	case apperr.Degraded:
		return slog.LevelWarn
	default:
		return slog.LevelError
	}
}
