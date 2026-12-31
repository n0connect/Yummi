package llm

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"syscall"

	"github.com/cloudwego/eino-ext/components/model/openai"
	goopenai "github.com/meguminnnnnnnnn/go-openai"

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

// transientStatuses are the answers of a busy server, or of a gateway in front of one,
// that the same request may not get again.
var transientStatuses = []int{
	http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout,
}

// IsTransient reports whether a chat model may answer the same request when it is sent
// again: the server was busy, or the connection was reset. It goes by the status and the
// kind of err and never by its text, where the port of the server or a number of tokens
// looks like a status.
func IsTransient(err error) bool {
	return slices.Contains(transientStatuses, chatStatus(err)) || errors.Is(err, syscall.ECONNRESET)
}

// chatStatus returns the status that the server of a chat model answered with, or 0 when
// err is no answer. The library has one error for an answer that gives a reason, and
// another for the rest, such as the page of a gateway.
func chatStatus(err error) int {
	var reason *openai.APIError
	if errors.As(err, &reason) {
		return reason.HTTPStatusCode
	}
	var page *goopenai.RequestError
	if errors.As(err, &page) {
		return page.HTTPStatusCode
	}
	return 0
}
