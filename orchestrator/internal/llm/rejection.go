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
