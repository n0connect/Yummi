package main

import (
	"errors"
	"os"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/input"
	"github.com/go-rod/rod/lib/proto"
)

// Mouse, keyboard and clipboard steps of browser_interact. Each reports whether
// the browser took it: an action that did not happen must not be told to the
// agent as done.

const (
	mouseSteps    = 5
	dragSteps     = 10
	clipboardFile = "/tmp/yummi_clipboard.txt"
)

func dragMouse(page *rod.Page, from, to proto.Point) error {
	if err := page.Mouse.MoveTo(from); err != nil {
		return wrapFailure(codeBrowserAction, err, "move to drag source")
	}
	if err := page.Mouse.Down(proto.InputMouseButtonLeft, 1); err != nil {
		return wrapFailure(codeBrowserAction, err, "hold mouse button")
	}
	moveErr := page.Mouse.MoveLinear(to, dragSteps)
	// Always let go, or every later click of this page would be a drag.
	upErr := page.Mouse.Up(proto.InputMouseButtonLeft, 1)
	if err := errors.Join(moveErr, upErr); err != nil {
		return wrapFailure(codeBrowserAction, err, "drag to destination")
	}
	return nil
}

func scrollMouse(page *rod.Page, x, y float64) error {
	if err := page.Mouse.Scroll(x, y, mouseSteps); err != nil {
		return wrapFailure(codeBrowserAction, err, "scroll")
	}
	return nil
}

var namedKeys = map[string]input.Key{
	"enter": input.Enter, "tab": input.Tab, "space": input.Space,
	"escape": input.Escape, "esc": input.Escape,
	"backspace": input.Backspace, "delete": input.Delete,
	"arrowdown": input.ArrowDown, "down": input.ArrowDown,
	"arrowup": input.ArrowUp, "up": input.ArrowUp,
	"arrowleft": input.ArrowLeft, "left": input.ArrowLeft,
	"arrowright": input.ArrowRight, "right": input.ArrowRight,
}

// pressKey presses a named key; anything else is inserted as text.
func pressKey(page *rod.Page, value string) error {
	name := strings.ToLower(strings.TrimSpace(value))
	var err error
	if key, ok := namedKeys[name]; ok {
		err = page.Keyboard.Press(key)
	} else if name == "ctrl+a" || name == "control+a" {
		_, err = page.Timeout(1 * time.Second).Eval(`() => document.execCommand('selectAll')`)
	} else {
		err = page.InsertText(value)
	}
	if err != nil {
		return wrapFailure(codeBrowserAction, err, "press key %s", value)
	}
	return nil
}

// writeClipboard keeps a copy in a file, because a headless page is often not
// allowed to use the real clipboard; readClipboard falls back to it.
func writeClipboard(page *rod.Page, text string) error {
	_, pageErr := page.Timeout(1*time.Second).Eval(`(text) => navigator.clipboard.writeText(text)`, text)
	if err := os.WriteFile(clipboardFile, []byte(text), 0o600); err != nil {
		return wrapFailure(codeBrowserAction, errors.Join(pageErr, err), "write clipboard")
	}
	return nil
}
