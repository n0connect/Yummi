// Package apperr is the CLI's error module. Every failure path carries a
// registered Code; the codes of the services have modules of their own
// (orchestrator/internal/apperr, gateway/src/error.rs).
package apperr

import (
	"errors"
	"fmt"
)

// Code is one registered failure. Its ID is stable: it is what a user quotes.
type Code struct {
	id   string
	hint string
}

// ID returns the stable identifier, e.g. "CLI-DCK-001".
func (c *Code) ID() string { return c.id }

// Hint returns what the user can do next.
func (c *Code) Hint() string { return c.hint }

var registry []*Code

func define(id, hint string) *Code {
	code := &Code{id: id, hint: hint}
	registry = append(registry, code)
	return code
}

// All returns every registered code.
func All() []*Code { return append([]*Code(nil), registry...) }

// The registry. Add a code where it belongs, never rename or reuse an ID.
var (
	// Unclassified marks an error that reached the user without a code: a bug.
	Unclassified = define("CLI-GEN-001", "Run yummi --doctor.")
	Usage        = define("CLI-USE-001", "Run yummi --help for the options.")

	ConfigRead  = define("CLI-CFG-001", "Check that ~/.yummi/config.yaml is readable.")
	ConfigParse = define("CLI-CFG-002", "Correct ~/.yummi/config.yaml, or delete it to use the defaults.")
	URLInvalid  = define("CLI-CFG-003", "Correct YUMMI_UI_URL, e.g. http://127.0.0.1:9080.")

	ExternalFailed = define("CLI-EXT-001", "The output above comes from the program that failed. Check that Docker is running.")
	DiskUnknown    = define("CLI-SYS-001", "The free disk space could not be read.")

	OrchestratorMissing = define("CLI-ORC-001", "Build it with make _build-orchestrator, or set YUMMI_ORCHESTRATOR_BINARY.")
	OrchestratorStart   = define("CLI-ORC-002", "Check the log file in ~/.yummi/logs.")
	NotReady            = define("CLI-ORC-003", "Start the services with yummi --start and check them with yummi --status.")

	BrowserMissing = define("CLI-WEB-001", "Install Chromium, Chrome or Edge, or set YUMMI_UI_BROWSER to an app-capable browser binary.")
)

// Error is a coded failure.
type Error struct {
	code  *Code
	text  string
	cause error
}

// New returns a coded error.
func New(code *Code, format string, args ...any) error {
	return &Error{code: code, text: fmt.Sprintf(format, args...)}
}

// Wrap attaches a code and context to err. Its text reads "context: err".
func Wrap(code *Code, err error, format string, args ...any) error {
	return &Error{code: code, text: fmt.Sprintf(format, args...), cause: err}
}

func (e *Error) Error() string {
	if e.cause == nil {
		return e.text
	}
	return e.text + ": " + e.cause.Error()
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.cause }

// CodeOf returns the code closest to the origin of err.
func CodeOf(err error) *Code {
	code := Unclassified
	var e *Error
	for errors.As(err, &e) {
		code, err = e.code, e.cause
	}
	return code
}
