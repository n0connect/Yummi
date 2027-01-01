package main

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// failureCode is a registered failure of this program. Its id is stable: it
// stands in the log and in what the agent is told.
type failureCode struct {
	id string
	// quiet marks a request that was turned down for a reason the caller can fix.
	// Nothing is broken, so it is logged at info level.
	quiet bool
}

var failureCodes []*failureCode

func defineFailure(id string, quiet bool) *failureCode {
	code := &failureCode{id: id, quiet: quiet}
	failureCodes = append(failureCodes, code)
	return code
}

// The registry. Add a code where it belongs, never rename or reuse an id.
var (
	// codeUnclassified marks an error that reached the tool boundary without a
	// code. Seeing it in the log is a bug: give that failure path its own code.
	codeUnclassified = defineFailure("SB-GEN-001", false)

	codeRuntimeRefused = defineFailure("SB-RUN-001", false) // not inside the sandbox container
	codeToolMissing    = defineFailure("SB-RUN-002", false) // a program of the image is not there
	codeToolFailed     = defineFailure("SB-RUN-003", true)  // a program ran and reported a failure
	codeInterrupted    = defineFailure("SB-RUN-004", true)  // the call was canceled or ran out of time

	codeArgument    = defineFailure("SB-ARG-001", true) // a tool argument is missing or not valid
	codeFileRefused = defineFailure("SB-FIL-001", true) // a path cannot be used

	codeBrowserStart    = defineFailure("SB-BRW-001", false)
	codeBrowserSession  = defineFailure("SB-BRW-002", true)
	codeBrowserNavigate = defineFailure("SB-BRW-003", true)
	codeBrowserElement  = defineFailure("SB-BRW-004", true) // unknown or outdated element reference
	codeBrowserAction   = defineFailure("SB-BRW-005", true)
	codeBrowserCapture  = defineFailure("SB-BRW-006", false)
	codeBrowserStorage  = defineFailure("SB-BRW-007", false)

	codeResearchOff         = defineFailure("SB-RES-001", true) // switched off or not configured
	codeResearchDenied      = defineFailure("SB-RES-002", true) // the gateway policy says no
	codeResearchUnavailable = defineFailure("SB-RES-003", false)
	codeResearchReply       = defineFailure("SB-RES-004", false) // unusable answer of a source or provider
	codeResearchSource      = defineFailure("SB-RES-005", true)  // the URL is not a public source

	codeTerminal        = defineFailure("SB-TRM-001", false)
	codeTerminalUnknown = defineFailure("SB-TRM-002", true)

	codeBridgeStart = defineFailure("SB-BRG-001", false) // REA or Burp could not be reached
	codeBridgeCall  = defineFailure("SB-BRG-002", true)
)

// failure is a coded error. Unlike in the orchestrator, the whole text is for the
// caller: the agent works inside this sandbox and needs a tool's own words to
// correct itself. Secrets are kept out where they arise (see research_tools.go).
type failure struct {
	code  *failureCode
	text  string
	cause error
}

func newFailure(code *failureCode, format string, args ...any) error {
	return &failure{code: code, text: fmt.Sprintf(format, args...)}
}

// wrapFailure attaches a code and context to err. Its text reads "context: err".
func wrapFailure(code *failureCode, err error, format string, args ...any) error {
	return &failure{code: code, text: fmt.Sprintf(format, args...), cause: err}
}

func (f *failure) Error() string {
	if f.cause == nil {
		return f.text
	}
	return f.text + ": " + f.cause.Error()
}

func (f *failure) Unwrap() error { return f.cause }

// codeOf returns the code closest to the origin of err.
func codeOf(err error) *failureCode {
	code := codeUnclassified
	var f *failure
	for errors.As(err, &f) {
		code, err = f.code, f.cause
	}
	return code
}

// failResult is the boundary: it logs err under its code and turns it into an MCP
// tool-execution failure (not a Go error — a tool that ran and failed is a normal
// MCP result per spec, distinct from a protocol-level error).
func failResult(err error) (*mcp.CallToolResult, any, error) {
	logFailure("tool call failed", err)
	text := fmt.Sprintf("%s (%s)", err, codeOf(err).id)
	var approval *researchEgressError
	if errors.As(err, &approval) {
		// The orchestrator reads this request as strict JSON, so no code follows it.
		request, _ := json.Marshal(approval)
		text = string(request)
	}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
}

// refuse is failResult for an argument that cannot be used.
func refuse(format string, args ...any) (*mcp.CallToolResult, any, error) {
	return failResult(newFailure(codeArgument, format, args...))
}
