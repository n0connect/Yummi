package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/n0connect/yummi/shared/toolspec"
)

type browserManager struct {
	mu     sync.Mutex
	driver BrowserDriver
}

var globalBrowser = &browserManager{}

func (m *browserManager) shutdown() error {
	m.mu.Lock()
	driver := m.driver
	m.driver = nil
	m.mu.Unlock()
	if driver == nil {
		return nil
	}
	return driver.Close()
}

func (m *browserManager) getDriver() BrowserDriver {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.driver == nil {
		m.driver = NewRodDriver()
	}
	return m.driver
}

// ── browser_open ─────────────────────────────────────────────────────────────

func browserOpenHandler(ctx context.Context, _ *mcp.CallToolRequest, args toolspec.BrowserOpenArgs) (*mcp.CallToolResult, any, error) {
	u := strings.TrimSpace(args.URL)
	if u == "" {
		u = strings.TrimSpace(args.Target)
	}
	if u == "" {
		u = strings.TrimSpace(args.URI)
	}
	if u == "" {
		return refuse("url is required")
	}
	if err := toolspec.RefuseFlag("url", u); err != nil {
		return refuse("%s", err)
	}
	waitMs := args.WaitMs
	if waitMs < 0 {
		waitMs = 0
	}
	if waitMs > 10000 {
		waitMs = 10000
	}

	driver := globalBrowser.getDriver()
	info, err := driver.Open(ctx, OpenParams{
		URL:       u,
		WaitUntil: args.WaitUntil,
		WaitMs:    waitMs,
		Session:   args.Session,
		Headers:   args.Headers,
		Headless:  args.Headless,
	})
	if err != nil {
		return refuse("browser_open failed: %v", err)
	}

	var text strings.Builder
	fmt.Fprintf(&text, "Navigated to: %s\nTitle: %s\nHTTP status: %d (0 = unavailable/non-HTTP)\n", info.URL, info.Title, info.HTTPStatus)
	if info.InitialSnapshot != nil && info.InitialSnapshot.TreeText != "" {
		text.WriteString("\n--- Accessibility Snapshot ---\n")
		text.WriteString(info.InitialSnapshot.TreeText)
	}

	return textResult(text.String())
}

// ── browser_snapshot ─────────────────────────────────────────────────────────

func browserSnapshotHandler(ctx context.Context, _ *mcp.CallToolRequest, args toolspec.BrowserSnapshotArgs) (*mcp.CallToolResult, any, error) {
	interOnly := true
	if args.InteractiveOnly != nil {
		interOnly = *args.InteractiveOnly
	}
	if args.Full {
		interOnly = false
	}
	compact := true
	if args.Compact != nil {
		compact = *args.Compact
	}
	depth := args.Depth
	if depth <= 0 {
		depth = 4
	}

	driver := globalBrowser.getDriver()
	snap, err := driver.Snapshot(ctx, interOnly, compact, depth, args.Selector)
	if err != nil {
		return refuse("browser_snapshot failed: %v", err)
	}
	return textResult(snap.TreeText)
}

// ── browser_interact ─────────────────────────────────────────────────────────

func browserInteractHandler(ctx context.Context, _ *mcp.CallToolRequest, args toolspec.BrowserInteractArgs) (*mcp.CallToolResult, any, error) {
	act := strings.TrimSpace(args.Action)
	if act == "" {
		return refuse("action is required")
	}

	ref := strings.TrimSpace(args.Ref)
	if ref == "" {
		ref = strings.TrimSpace(args.Element)
	}

	selector := strings.TrimSpace(args.Selector)
	target := strings.TrimSpace(args.Target)
	if ref == "" && target != "" {
		if strings.HasPrefix(target, "@e") {
			ref = target
		} else if selector == "" {
			selector = target
		}
	}

	val := args.Value
	if val == "" {
		val = args.Text
	}
	if val == "" {
		val = args.Val
	}
	if val == "" {
		val = args.Key
	}

	toRef := strings.TrimSpace(args.ToRef)
	if toRef == "" {
		toRef = strings.TrimSpace(args.ToElement)
	}

	driver := globalBrowser.getDriver()
	res, err := driver.Interact(ctx, InteractParams{
		Action:       act,
		Ref:          ref,
		Selector:     selector,
		Value:        val,
		ScrollDir:    args.ScrollDir,
		ScrollAmount: args.ScrollAmount,
		X:            args.X,
		Y:            args.Y,
		ToX:          args.ToX,
		ToY:          args.ToY,
		ToRef:        toRef,
		Width:        args.Width,
		Height:       args.Height,
		Duration:     args.Duration,
	})
	if err != nil {
		return refuse("browser_interact error: %v", err)
	}

	var text strings.Builder
	text.WriteString(res.Message + "\n")
	if res.Navigated {
		fmt.Fprintf(&text, "Navigation detected -> New URL: %s (Title: %s)\n", res.CurrentURL, res.CurrentTitle)
		text.WriteString("Tip: Refs are now stale. Run browser_snapshot to see the new page elements.")
	}

	return textResult(text.String())
}

// ── browser_eval ─────────────────────────────────────────────────────────────

func browserEvalHandler(ctx context.Context, _ *mcp.CallToolRequest, args toolspec.BrowserEvalArgs) (*mcp.CallToolResult, any, error) {
	script := strings.TrimSpace(args.Script)
	if script == "" {
		script = strings.TrimSpace(args.Expression)
	}
	if script == "" {
		script = strings.TrimSpace(args.Code)
	}
	if script == "" {
		script = strings.TrimSpace(args.JS)
	}
	if script == "" {
		return refuse("script is required")
	}

	driver := globalBrowser.getDriver()
	val, err := driver.Eval(ctx, script)
	if err != nil {
		return refuse("browser_eval error: %v", err)
	}

	outJSON, _ := json.MarshalIndent(val, "", "  ")
	return textResult(string(outJSON))
}

// ── browser_screenshot ───────────────────────────────────────────────────────

func browserScreenshotHandler(ctx context.Context, _ *mcp.CallToolRequest, args toolspec.BrowserScreenshotArgs) (*mcp.CallToolResult, any, error) {
	outPath := strings.TrimSpace(args.OutputFile)
	if outPath == "" {
		outPath = strings.TrimSpace(args.Path)
	}
	if outPath == "" {
		outPath = strings.TrimSpace(args.Filename)
	}
	if outPath == "" {
		outPath = strings.TrimSpace(args.File)
	}

	driver := globalBrowser.getDriver()
	res, err := driver.Screenshot(ctx, args.FullPage, args.Annotate, outPath)
	if err != nil {
		return refuse("browser_screenshot error: %v", err)
	}

	msg := fmt.Sprintf("Screenshot saved to: %s (%dx%d)", res.FilePath, res.Width, res.Height)
	return textResult(msg)
}

// ── browser_storage ─────────────────────────────────────────────────────────

func browserStorageHandler(ctx context.Context, _ *mcp.CallToolRequest, args toolspec.BrowserStorageArgs) (*mcp.CallToolResult, any, error) {
	act := strings.ToLower(strings.TrimSpace(args.Action))
	if act == "" {
		return refuse("action is required (get_cookies, get_storage, clear, save_state, load_state, set_cookie)")
	}

	driver := globalBrowser.getDriver()
	res, err := driver.Storage(ctx, StorageParams{
		Action: act,
		Path:   args.Path,
		Name:   args.Name,
		Value:  args.Value,
		Domain: args.Domain,
	})
	if err != nil {
		return refuse("browser_storage error: %v", err)
	}

	if act == "get_cookies" {
		b, _ := json.MarshalIndent(res.Cookies, "", "  ")
		return textResult(string(b))
	}
	if act == "get_storage" {
		b, _ := json.MarshalIndent(res.Storage, "", "  ")
		return textResult(string(b))
	}
	return textResult(res.Message)
}

// ── browser_tabs ────────────────────────────────────────────────────────────

func browserTabsHandler(ctx context.Context, _ *mcp.CallToolRequest, args toolspec.BrowserTabsArgs) (*mcp.CallToolResult, any, error) {
	act := strings.TrimSpace(args.Action)
	if act == "" {
		return refuse("action is required (list, new, switch, close)")
	}

	driver := globalBrowser.getDriver()
	res, err := driver.Tabs(ctx, act, args.TabID, args.URL)
	if err != nil {
		return refuse("browser_tabs error: %v", err)
	}

	if act == "list" {
		var b strings.Builder
		b.WriteString("Open Tabs:\n")
		for _, tab := range res.Tabs {
			marker := " "
			if tab.IsActive {
				marker = "*"
			}
			fmt.Fprintf(&b, " [%s] Tab %d: %s (%s)\n", marker, tab.ID, tab.Title, tab.URL)
		}
		return textResult(b.String())
	}

	return textResult(fmt.Sprintf("tab action %s completed", act))
}

// ── browser_logs ────────────────────────────────────────────────────────────

func browserLogsHandler(ctx context.Context, _ *mcp.CallToolRequest, args toolspec.BrowserLogsArgs) (*mcp.CallToolResult, any, error) {
	driver := globalBrowser.getDriver()
	res, err := driver.Logs(ctx, args.Filter, args.Clear)
	if err != nil {
		return refuse("browser_logs error: %v", err)
	}

	if len(res.Entries) == 0 {
		return textResult("No console logs captured.")
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Captured %d log entries:\n", len(res.Entries))
	for _, entry := range res.Entries {
		fmt.Fprintf(&b, "[%s] %s: %s\n", entry.Timestamp, entry.Type, entry.Text)
	}
	return textResult(b.String())
}

// registerBrowserTools registers all 8 browser tools onto the MCP server.
func registerBrowserTools(server *mcp.Server) {
	addTool(server, "browser_session", browserSessionHandler)
	addTool(server, "browser_open", browserOpenHandler)

	addTool(server, "browser_snapshot", browserSnapshotHandler)

	addTool(server, "browser_interact", browserInteractHandler)

	addTool(server, "browser_eval", browserEvalHandler)

	addTool(server, "browser_screenshot", browserScreenshotHandler)

	addTool(server, "browser_storage", browserStorageHandler)

	addTool(server, "browser_tabs", browserTabsHandler)

	addTool(server, "browser_logs", browserLogsHandler)
}

func browserSessionHandler(ctx context.Context, _ *mcp.CallToolRequest, args toolspec.BrowserSessionArgs) (*mcp.CallToolResult, any, error) {
	result, err := globalBrowser.getDriver().Session(ctx, args.Action)
	if err != nil {
		return failResult(err)
	}
	b, err := json.Marshal(result)
	if err != nil {
		return refuse("browser status encoding failed")
	}
	return textResult(string(b))
}
