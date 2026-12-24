// Package apperr is the orchestrator's error module. Every failure path carries
// a registered Code (see codes.go); the text of system errors goes to the log
// and never to a client.
package apperr

import (
	"errors"
	"fmt"
	"strings"
)

// Severity decides how loudly a failure is logged.
type Severity int

const (
	// Refused: the caller asked for something that is not possible. Nothing is broken.
	Refused Severity = iota
	// Degraded: a side effect was lost, the operation goes on.
	Degraded
	// Failed: the operation failed.
	Failed
)

// Code is one registered failure. Its ID is stable: it stands in logs, API
// responses and support conversations, and the UI translates by it.
type Code struct {
	id       string
	status   int
	severity Severity
	message  string
}

// ID returns the stable identifier, e.g. "OR-AGT-002".
func (c *Code) ID() string { return c.id }

// Status returns the HTTP status the API answers with.
func (c *Code) Status() int { return c.status }

// Severity returns how the failure is logged.
func (c *Code) Severity() Severity { return c.severity }

// Message returns what the operator is told: what happened and what to do next.
func (c *Code) Message() string { return c.message }

var registry []*Code

func define(id string, status int, severity Severity, message string) *Code {
	code := &Code{id: id, status: status, severity: severity, message: message}
	registry = append(registry, code)
	return code
}

// All returns every registered code.
func All() []*Code { return append([]*Code(nil), registry...) }

// Error is a coded failure. text is written by this program and may be shown to
// the operator; cause may be a system error and is only for the log.
type Error struct {
	code  *Code
	text  string
	cause error
}

// New returns a coded error. Do not put the text of a system error into the
// arguments: use Wrap, which keeps it out of what the operator sees.
func New(code *Code, format string, args ...any) error {
	return &Error{code: code, text: fmt.Sprintf(format, args...)}
}

// Wrap attaches a code and context to err. Its text reads "context: err".
func Wrap(code *Code, err error, format string, args ...any) error {
	return &Error{code: code, text: fmt.Sprintf(format, args...), cause: err}
}

// Error returns the technical text, for the log.
func (e *Error) Error() string {
	if e.cause == nil {
		return e.text
	}
	return e.text + ": " + e.cause.Error()
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.cause }

// CodeOf returns the most specific code in err's chain: the one closest to the
// origin. An error that never got a code is Unclassified; nil has none.
func CodeOf(err error) *Code {
	if err == nil {
		return nil
	}
	code := Unclassified
	for e := next(err); e != nil; e = next(e.cause) {
		code = e.code
	}
	return code
}

// Describe returns the part of err that this program wrote, without the text of
// system errors. It is what the API may answer with.
func Describe(err error) string {
	var parts []string
	for e := next(err); e != nil; e = next(e.cause) {
		if e.text != "" {
			parts = append(parts, e.text)
		}
	}
	return strings.Join(parts, ": ")
}

// Public returns what a person may be shown for err: the registered message with
// the code to look it up by. Log err itself separately.
func Public(err error) string {
	code := CodeOf(err)
	return code.message + " (" + code.id + ")"
}

func next(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}
