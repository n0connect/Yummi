// Package console is the CLI's log module: the only place that writes to the
// terminal. Every line about what happened carries a tag; colour is dropped where
// the terminal does not show it.
package console

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/n0connect/yummi/internal/apperr"
)

const (
	reset  = "\033[0m"
	Bold   = "\033[1m"
	Dim    = "\033[2m"
	Green  = "\033[32m"
	Red    = "\033[31m"
	Yellow = "\033[33m"
	Cyan   = "\033[36m"
)

type tag struct{ label, colour string }

var (
	info    = tag{"[ INFO ]", Cyan}
	success = tag{"[ SUCCESS ]", Green}
	warn    = tag{"[ WARN ]", Yellow}
	fail    = tag{"[ FAIL ]", Red}
	failure = tag{"[ ERROR ]", Red}
)

// Info says what is being done.
func Info(w io.Writer, label, detail string) { step(w, info, label, detail) }

// Success says that a step worked.
func Success(w io.Writer, label, detail string) { step(w, success, label, detail) }

// Warn says that a step did not work and the program goes on.
func Warn(w io.Writer, label, detail string) { step(w, warn, label, detail) }

// Fail says that a check or a step did not work.
func Fail(w io.Writer, label, detail string) { step(w, fail, label, detail) }

// Error reports the failure that ends an operation, with its code and what the
// user can do about it.
func Error(w io.Writer, operation string, err error) {
	code := apperr.CodeOf(err)
	step(w, failure, code.ID(), operation+": "+err.Error())
	step(w, info, "next", code.Hint())
}

// Section prints the title of a group of steps.
func Section(w io.Writer, title string) { Line(w, "\n%s", Paint(Bold+Cyan, "══ "+title+" ══")) }

// Line prints plain output, such as the answer to --version.
func Line(w io.Writer, format string, args ...any) {
	// A closed or full terminal cannot be reported on the terminal.
	_, _ = fmt.Fprintf(w, format+"\n", args...)
}

func step(w io.Writer, t tag, label, detail string) {
	Line(w, "%s %s  %s", Paint(Bold+t.colour, t.label), Paint(Bold, printable(label)), printable(detail))
}

// printable keeps text from other programs from moving the cursor or forging a
// line of its own.
func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, text)
}

// Paint colours text for a terminal that shows colours.
func Paint(style, text string) string {
	if !coloursEnabled() {
		return text
	}
	return style + text + reset
}

func coloursEnabled() bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	// Classic Windows consoles print the codes; Windows Terminal and CI do not.
	return runtime.GOOS != "windows" || os.Getenv("WT_SESSION") != "" || os.Getenv("CI") != ""
}
