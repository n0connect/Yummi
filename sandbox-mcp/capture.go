package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/n0connect/yummi/shared/capped"
	"github.com/n0connect/yummi/shared/toolspec"
)

const (
	maxOutputBytes = 1 << 20 // 1 MiB, mirrors orchestrator's sandbox.Bridge cap
	execTimeout    = 10 * time.Minute
)

// runCommand runs the program of cmd directly, never through a shell, so nothing in its
// arguments can mean more than an argument. A program that fails or is missing gives an
// MCP error result, not a Go error.
//
// With SaveTo the same text also goes into a file, so that a later step can read it as
// its input. A failed save is noted in the text and hides nothing of the result.
func runCommand(ctx context.Context, cmd toolspec.Command) (*mcp.CallToolResult, any, error) {
	if err := requireSandboxRuntime(); err != nil {
		return failResult(err)
	}
	ctx, cancel := context.WithTimeout(ctx, execTimeout)
	defer cancel()

	proc := exec.CommandContext(ctx, cmd.Program, cmd.Args...)
	proc.Env = append(os.Environ(), cmd.Env...)
	stdout, stderr := capped.New(maxOutputBytes), capped.New(maxOutputBytes)
	proc.Stdout, proc.Stderr = stdout, stderr

	runErr := proc.Run()
	out := stdout.String()
	if errText := stderr.String(); errText != "" {
		if out != "" {
			out += "\n--- stderr ---\n"
		}
		out += errText
	}
	if runErr != nil {
		code := codeToolFailed
		if errors.Is(runErr, exec.ErrNotFound) {
			code = codeToolMissing
		}
		logFailure("program failed", wrapFailure(code, runErr, "%s", cmd.Program), "output", out)
		if out == "" {
			out = runErr.Error()
		}
	}
	if cmd.SaveTo != "" {
		out += saveNote(cmd.SaveTo, out)
	}
	// The program's own words, unchanged: they are what the agent acts on.
	return &mcp.CallToolResult{IsError: runErr != nil, Content: []mcp.Content{&mcp.TextContent{Text: out}}}, nil, nil
}

// sandboxHome is the pentester UID's own home directory (sandbox/Dockerfile's
// `useradd --create-home` for UID 1000) and the fixed backstop output_file
// writes are confined to. output_file is a value the model chooses, and the
// model's choice can in turn be shaped by hostile content in scanned-target
// responses (the exact content-layer prompt-injection risk the orchestrator's
// threatscan package exists for) — so this floor stops an injected or
// mistaken path from landing outside the pentester user's own scratch space,
// even though the sandbox's root filesystem is otherwise writable.
var sandboxHome = "/home/pentester" // overridden in tests, which can't write under the real path

// hasPathPrefix reports whether p is lexically at or inside base — a pure
// string/path comparison, no filesystem access. Both arguments must already
// be resolved to the same degree (either both raw, or both passed through
// filepath.EvalSymlinks) or the comparison is meaningless. Equality (p ==
// base) counts as inside: writeConfinedFile's second call site compares a
// file's parent directory against sandboxHome, and a file living directly in
// sandboxHome (parent == sandboxHome itself) is the ordinary, valid case —
// rejecting it here would just mean a WriteFile attempt against the home
// directory path itself, which the OS already refuses on its own.
func hasPathPrefix(p, base string) bool {
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// writeConfinedFile writes content to path after confirming path is an
// absolute path that resolves inside sandboxHome (see sandboxHome's doc
// comment for why). Shared by every tool that accepts a model-chosen output
// path — saveNote's append-to-captured-output style, and consolidate_hosts'
// direct single-shot write — so the confinement logic exists in exactly one
// place. Returns the cleaned absolute path and an empty reason on success,
// or an empty path and a human-readable (unwrapped — callers embed it in
// their own message format) reason otherwise.
func writeConfinedFile(path string, content []byte) (clean string, reason string) {
	if !filepath.IsAbs(path) {
		return "", "must be an absolute path"
	}
	clean = filepath.Clean(path)
	if info, err := os.Lstat(clean); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", "output file must not be a symlink"
	}
	if !hasPathPrefix(clean, sandboxHome) {
		return "", fmt.Sprintf("must be under %s", sandboxHome)
	}
	dir := filepath.Dir(clean)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err.Error()
	}
	// dir may pre-exist as (or contain) a symlink planted by an earlier step;
	// re-resolve it, and sandboxHome the same way, before writing — comparing
	// a resolved dir against an unresolved sandboxHome would either falsely
	// reject (if sandboxHome itself sits behind a symlink) or, worse, falsely
	// accept an escape.
	realDir, dirErr := filepath.EvalSymlinks(dir)
	realHome, homeErr := filepath.EvalSymlinks(sandboxHome)
	if dirErr == nil && homeErr == nil && !hasPathPrefix(realDir, realHome) {
		return "", fmt.Sprintf("resolves outside %s", sandboxHome)
	}
	if err := os.WriteFile(clean, content, 0o600); err != nil {
		return "", err.Error()
	}
	return clean, ""
}

// saveNote writes content to path and returns a short status line to append
// to a tool's result text. path must be an absolute path under sandboxHome —
// sandbox-mcp's own working directory is fixed at /home/pentester regardless
// of whatever directory a separate shell command "cd"s into, so a relative
// path here would silently resolve against the wrong base.
func saveNote(path, content string) string {
	clean, reason := writeConfinedFile(path, []byte(content))
	if reason != "" {
		return fmt.Sprintf("\n\n[output_file %q was not saved: %s]", path, reason)
	}
	return fmt.Sprintf("\n\n[output saved to %s]", clean)
}
