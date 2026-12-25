package llm

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// maxErrorBody bounds what is read of a failed answer: the machine-readable
// reason (e.g. context_length_exceeded) stands at its start.
const maxErrorBody = 4 << 10

// Rejection turns an answer with an error status into a coded error. The body of
// the answer is the cause: it is logged, and callers can still search its text.
func Rejection(server string, resp *http.Response) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	reason := errors.New(strings.TrimSpace(string(body)))
	if err != nil {
		reason = errors.Join(reason, err)
	}
	return apperr.Wrap(apperr.ModelRejected, reason, "%s http %d", server, resp.StatusCode)
}

// overflowMarkers are the substrings that identify a model-context-window
// overflow in a provider error. OpenRouter documents the machine-readable form
// as error.metadata.error_type == "context_length_exceeded" (HTTP 400); the
// message text varies by upstream provider, so the marker list is deliberately
// a set of phrasings rather than one exact string. Matched case-insensitively
// against the full error text, which includes the provider's message.
var overflowMarkers = []string{
	"context_length_exceeded",
	"maximum context length",
	"context window",
	"prompt is too long",
	"too many input tokens",
	"exceeds the model's context",
	// Ollama's native API phrasing for the same condition.
	"exceeds the context length",
}

// IsContextOverflow reports whether err says the request exceeded the model's
// context window. Used to route an overflow to compaction instead of treating
// it like a transient failure: retrying the identical prompt can never succeed.
func IsContextOverflow(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, m := range overflowMarkers {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}
