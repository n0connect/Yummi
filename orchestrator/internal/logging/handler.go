package logging

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/modeltext"
)

const (
	codeKey = "code"
	// maxValueBytes bounds one logged value; the rest is counted, not written.
	maxValueBytes = 4 << 10
	redacted      = "[redacted]"
)

var (
	secretKey = regexp.MustCompile(`(?i)(api[_-]?key|token|secret|passw(or)?d|authorization|cookie|credential)`)
	// Shapes of real credentials that can turn up inside other text, e.g. in a
	// command or in the answer of a model server.
	secretValue = regexp.MustCompile(`(?i)(\bsk-[a-z0-9_-]{16,}|\bgh[pousr]_[a-z0-9]{20,}|\bAKIA[0-9A-Z]{16}\b|\bbearer\s+[a-z0-9._~+/-]{16,}=*)`)
)

// handler cleans every record once and hands the same attributes to the JSON
// output and to the buffer.
type handler struct {
	next   slog.Handler
	buffer *Buffer
	// attrs were added with Logger.With. They belong to this handler value alone:
	// other loggers must not inherit them.
	attrs []slog.Attr
	group string
}

func (h *handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	attrs := append([]slog.Attr(nil), h.attrs...)
	r.Attrs(func(a slog.Attr) bool {
		attrs = append(attrs, h.prefixed(a))
		return true
	})
	attrs = withCode(attrs)
	for i := range attrs {
		attrs[i] = clean(attrs[i])
	}
	record := slog.NewRecord(r.Time, r.Level, clean(slog.String("", r.Message)).Value.String(), r.PC)
	record.AddAttrs(attrs...)
	h.buffer.push(entryOf(record, attrs))
	return h.next.Handle(ctx, record)
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	child := *h
	child.attrs = append([]slog.Attr(nil), h.attrs...)
	for _, a := range attrs {
		child.attrs = append(child.attrs, h.prefixed(a))
	}
	return &child
}

func (h *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	child := *h
	child.group = h.group + name + "."
	return &child
}

func (h *handler) prefixed(a slog.Attr) slog.Attr {
	a.Key = h.group + a.Key
	return a
}

// withCode gives a line that carries an error the code of that error.
func withCode(attrs []slog.Attr) []slog.Attr {
	var found error
	for _, a := range attrs {
		if a.Key == codeKey {
			return attrs
		}
		if err, ok := a.Value.Any().(error); ok && found == nil {
			found = err
		}
	}
	if found == nil {
		return attrs
	}
	return append(attrs, slog.String(codeKey, apperr.CodeOf(found).ID()))
}

// clean hides secrets and bounds the value. Numbers, booleans, times and
// durations pass unchanged.
func clean(a slog.Attr) slog.Attr {
	a.Value = a.Value.Resolve()
	if secretKey.MatchString(a.Key) && mayHoldText(a.Value.Kind()) {
		return slog.String(a.Key, redacted)
	}
	switch a.Value.Kind() {
	case slog.KindString:
		return slog.String(a.Key, bounded(a.Value.String()))
	case slog.KindAny:
		return slog.String(a.Key, bounded(fmt.Sprint(a.Value.Any())))
	case slog.KindGroup:
		members := a.Value.Group()
		cleaned := make([]slog.Attr, len(members))
		for i, member := range members {
			cleaned[i] = clean(member)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(cleaned...)}
	default:
		return a
	}
}

func bounded(text string) string {
	text = secretValue.ReplaceAllString(text, redacted)
	if len(text) <= maxValueBytes {
		return text
	}
	cut := modeltext.Cut(text, maxValueBytes)
	return strings.Clone(text[:cut]) + fmt.Sprintf(" …(%d bytes cut)", len(text)-cut)
}

// mayHoldText tells a secret ("token": "abc") from a count ("tokens": 512).
func mayHoldText(kind slog.Kind) bool {
	return kind == slog.KindString || kind == slog.KindAny || kind == slog.KindGroup
}
