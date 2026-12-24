package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
)

// problem is the RFC 7807 body of every error response. Clients should go by
// code; title and detail are English text for people. System text (SQL, paths,
// answers of other servers) is only in the log, under the same code.
type problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
	// Cause is the failure behind this one, when it is a different one.
	Cause *problemCause `json:"cause,omitempty"`
}

type problemCause struct {
	Code  string `json:"code"`
	Title string `json:"title"`
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		// The status is already sent; the client sees a cut-off body.
		logging.Failure("write response", apperr.Wrap(apperr.EncodeFailed, err, "encode response"))
	}
}

// writeError logs a failure and answers with its code. err may be nil when the
// code says it all.
func writeError(w http.ResponseWriter, code *apperr.Code, err error) {
	body := problem{Type: "about:blank", Title: code.Message(), Status: code.Status(), Code: code.ID()}
	if err == nil {
		logging.Refusal("request refused", code)
	} else {
		logging.Failure("request failed", apperr.Wrap(code, err, "%s", code.ID()))
		body.Detail = apperr.Describe(err)
		if cause := apperr.CodeOf(err); cause != code && cause != apperr.Unclassified {
			body.Cause = &problemCause{Code: cause.ID(), Title: cause.Message()}
		}
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(code.Status())
	if err := json.NewEncoder(w).Encode(body); err != nil {
		logging.Failure("write error response", apperr.Wrap(apperr.EncodeFailed, err, "encode problem"))
	}
}

// reject refuses a request and says which part of it is wrong.
func reject(w http.ResponseWriter, code *apperr.Code, format string, args ...any) {
	writeError(w, code, apperr.New(code, format, args...))
}

// codeFor returns err's own code when it is one of the known outcomes of an
// operation, and otherwise the code for that operation having failed.
func codeFor(err error, failed *apperr.Code, known ...error) *apperr.Code {
	for _, outcome := range known {
		if errors.Is(err, outcome) {
			return apperr.CodeOf(err)
		}
	}
	return failed
}

// unreachable logs a failed status question and answers it as a status, not as
// an error: the panels that ask keep polling and show the state.
func unreachable(w http.ResponseWriter, operation string, err error, fields map[string]any) {
	logging.Failure(operation, err)
	body := map[string]any{"status": "unreachable", "error": apperr.Public(err)}
	for key, value := range fields {
		body[key] = value
	}
	writeJSON(w, http.StatusOK, body)
}

// decodeOptional reads a JSON body that may be missing altogether. A body that is
// there but malformed is refused, not read as "nothing given".
func decodeOptional(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(r.Body).Decode(into); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, apperr.BodyInvalid, err)
		return false
	}
	return true
}
