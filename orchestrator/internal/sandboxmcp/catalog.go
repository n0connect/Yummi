package sandboxmcp

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/n0connect/yummi/shared/toolspec"
)

// describe holds, for every tool that the server implements itself, how a call of it
// reads in the execution record, the approval prompt and the audit trail. A tool that
// runs one program needs none: its own command line says it all.
var describe = map[string]func(args map[string]any) string{
	"rea_list_tools":      func(a map[string]any) string { return renderNameFilter("rea_list_tools", a) },
	"rea_call_tool":       func(a map[string]any) string { return renderCallTool("rea_call_tool", a) },
	"burp_list_tools":     func(map[string]any) string { return "burp_list_tools" },
	"burp_call_tool":      func(a map[string]any) string { return renderCallTool("burp_call_tool", a) },
	"consolidate_hosts":   renderConsolidate,
	"passive_recon_batch": renderPassiveReconBatch,
	"term_open":           renderTermOpen,
	"term_run":            renderTermRun,
	"term_read":           renderTermRead,
	"term_wait":           renderTermWait,
	"term_keys":           renderTermKeys,
	"term_list":           func(map[string]any) string { return "term_list" },
	"term_close":          renderTermClose,
	"browser_open":        renderBrowserOpen,
	"browser_snapshot":    renderBrowserSnapshot,
	"browser_interact":    renderBrowserInteract,
	"browser_eval":        renderBrowserEval,
	"browser_screenshot":  renderBrowserScreenshot,
	"browser_storage":     renderBrowserStorage,
	"browser_tabs":        renderBrowserTabs,
	"browser_logs":        renderBrowserLogs,
	"browser_session":     func(a map[string]any) string { return fmt.Sprintf("browser_session action=%v", a["action"]) },
	"web_search":          func(a map[string]any) string { return fmt.Sprintf("web_search query=%q", a["query"]) },
	"web_fetch":           renderWebFetch,
}

// Target returns the network target named by tool's schema, or ("", false)
// for an unknown tool or a missing/empty target field.
func Target(tool string, args map[string]any) (string, bool) {
	spec, ok := toolspec.Lookup(tool)
	if !ok {
		return "", false
	}
	v, _ := args[spec.Target].(string)
	return v, v != ""
}

// NeedsTarget reports whether tool's schema names a network-target field at
// all — false for a tool without a target (checksec_audit, radare2_disasm,
// consolidate_hosts: pure local file analysis, no network contact). The
// executor's MCP dispatch path (processMCP) uses this to decide whether a
// gateway scope check applies at all, rather than treating "no target field
// in this schema" the same as "the target field is present but empty" —
// those used to collapse to the same (\"\", false) from Target() alone,
// which made every no-target tool fail every real dispatch with "no target
// found in arguments" (or, if that check were skipped, a follow-on gateway
// scope check against a literal empty-string target, which also fails
// fail-closed) — confirmed nothing ever wired around it. Discovered while
// designing consolidate_hosts, whose file-only shape hits the exact same
// gap.
func NeedsTarget(tool string) bool {
	spec, ok := toolspec.Lookup(tool)
	return ok && spec.Target != ""
}

// TargetRequired reports whether tool's target, when it names one at all, must be set
// on every call — false only for a target field the tool's own schema makes genuinely
// optional (e.g. browser_tabs' url, which matters solely for action=new). An unknown
// tool has no target to require, matching NeedsTarget's own ok-gated shape.
func TargetRequired(tool string) bool {
	spec, ok := toolspec.Lookup(tool)
	return ok && spec.TargetRequired()
}

// RenderCommand is what a call of tool runs, for the people and the rules that judge
// it. For most tools that is the exact command line, quoted for a shell.
func RenderCommand(tool string, args map[string]any) string {
	spec, known := toolspec.Lookup(tool)
	if known && spec.RunsProgram() {
		if line, err := commandLine(spec, args); err == nil {
			return line
		}
		// The server refuses this call too. Until then its arguments are shown.
	}
	render := describe[tool]
	if render == nil {
		render = func(map[string]any) string { return tool }
	}
	return withOmitted(render, args)
}

// commandLine renders the program that the sandbox runs for args.
func commandLine(spec toolspec.Tool, args map[string]any) (string, error) {
	cmd, err := spec.Build(args, func(name string) (string, error) {
		return toolspec.WordlistPath(toolspec.WordlistDir, name)
	})
	if err != nil {
		return "", err
	}
	words := make([]string, 0, len(cmd.Args)+1)
	for _, word := range append([]string{cmd.Program}, cmd.Args...) {
		quoted, err := syntax.Quote(word, syntax.LangBash)
		if err != nil {
			return "", fmt.Errorf("quote %q: %w", word, err)
		}
		words = append(words, quoted)
	}
	line := strings.Join(words, " ")
	if cmd.SaveTo != "" {
		line += "  [saves output to " + cmd.SaveTo + "]"
	}
	return line, nil
}

// withOmitted renders args and adds every one that the text leaves out. The server
// accepts more names than a renderer knows, and who approves the call has to read all
// of it.
func withOmitted(render func(map[string]any) string, args map[string]any) string {
	shown := render(args)
	text := shown
	for _, name := range slices.Sorted(maps.Keys(args)) {
		value := args[name]
		if s, ok := value.(string); value == nil || ok && strings.TrimSpace(s) == "" {
			continue
		}
		if !shows(render, shown, args, name) {
			text += " " + name + "=" + compactJSON(value)
		}
	}
	return text
}

// shows reports whether shown, the rendered args, tells the value of one of them: the
// text has to change without it, and has to hold the value itself.
func shows(render func(map[string]any) string, shown string, args map[string]any, name string) bool {
	without := maps.Clone(args)
	delete(without, name)
	if render(without) == shown {
		return false
	}
	var value any
	if json.Unmarshal([]byte(compactJSON(args[name])), &value) != nil {
		return false
	}
	items, isList := value.([]any)
	if !isList {
		items = []any{value}
	}
	return !slices.ContainsFunc(items, func(item any) bool { return !holds(shown, item) })
}

// holds reports whether shown contains one value. A flag has no value of its own:
// that the text changes with it is enough.
func holds(shown string, value any) bool {
	switch v := value.(type) {
	case bool:
		return true
	case string:
		quoted := strconv.Quote(v)
		return strings.Contains(shown, strings.TrimSpace(v)) || strings.Contains(shown, quoted[1:len(quoted)-1])
	default:
		return strings.Contains(shown, compactJSON(v))
	}
}

// compactJSON writes a value the way the server receives it, without the escapes that
// only HTML needs.
func compactJSON(value any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return fmt.Sprintf("%v", value)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// Strings returns every text in the arguments of a call, however deep it lies.
func Strings(args map[string]any) []string {
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			out = append(out, v)
		case []any:
			for _, item := range v {
				walk(item)
			}
		case map[string]any:
			for _, key := range slices.Sorted(maps.Keys(v)) {
				walk(v[key])
			}
		}
	}
	walk(args)
	return out
}

// renderIntField reads a numeric field from a map[string]any tolerant of
// both float64 (the type every JSON number decodes to under `any`, the real
// MCP round-trip's shape) and a native Go int (a literal passed directly in
// tests or other Go-side callers).
func renderIntField(a map[string]any, key string) (int, bool) {
	switch v := a[key].(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	default:
		return 0, false
	}
}

// renderStringList reads a map[string]any field tolerant of both a native
// []string (Go-side tests, direct calls) and the []any a JSON-decoded map
// produces (the real MCP round-trip) — shared by any renderX function that
// takes a list argument.
func renderStringList(v any) []string {
	switch v := v.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// renderNameFilter and renderCallTool back the REA/Burp MCP bridge tools
// (rea_list_tools, rea_call_tool, burp_call_tool), which all share the same
// generic pass-through shape — see rea.go and burp_bridge.go.
func renderNameFilter(tool string, a map[string]any) string {
	filter, _ := a["name_filter"].(string)
	if filter == "" {
		return tool
	}
	return fmt.Sprintf("%s name_filter=%q", tool, filter)
}

func renderCallTool(tool string, a map[string]any) string {
	name, _ := a["tool_name"].(string)
	return tool + " tool=" + name
}

func renderConsolidate(a map[string]any) string {
	domain, _ := a["domain"].(string)
	output, _ := a["output_file"].(string)
	inputs := renderStringList(a["input_files"])
	s := fmt.Sprintf("consolidate_hosts domain=%s inputs=[%s] -> %s", domain, strings.Join(inputs, ", "), output)
	if b, _ := a["high_confidence_only"].(bool); b {
		s += " (high-confidence only)"
	}
	return s
}

func renderPassiveReconBatch(a map[string]any) string {
	domain, _ := a["domain"].(string)
	outputDir, _ := a["output_dir"].(string)
	sources := renderStringList(a["sources"])
	if len(sources) == 0 {
		for _, s := range toolspec.PassiveSources {
			sources = append(sources, s.Name)
		}
	}
	return fmt.Sprintf("passive_recon_batch domain=%s sources=[%s] -> %s/", domain, strings.Join(sources, ", "), outputDir)
}

// ---- terminal-session verbs (see sandbox-mcp/terminal.go) ----
//
// These render the control action for the execution record, approval prompt,
// and audit trail. renderTermRun deliberately embeds the raw command so the
// validator's classifyRisk (shell-chaining floor) and the operator's approval
// prompt both see exactly what will execute inside the session.

func renderTermOpen(a map[string]any) string {
	label, _ := a["label"].(string)
	if label == "" {
		label = "(auto)"
	}
	s := "term_open " + label
	cols, okc := renderIntField(a, "cols")
	rows, okr := renderIntField(a, "rows")
	if okc && okr && cols > 0 && rows > 0 {
		s += fmt.Sprintf(" (%dx%d)", cols, rows)
	}
	return s
}

func renderTermRun(a map[string]any) string {
	id, _ := a["id"].(string)
	cmd, _ := a["command"].(string)
	s := fmt.Sprintf("term_run[%s]: %s", id, cmd)
	// wait defaults to true; only annotate the fire-and-return case.
	if w, ok := a["wait"].(bool); ok && !w {
		s += "  (no-wait)"
	}
	return s
}

func renderTermRead(a map[string]any) string {
	id, _ := a["id"].(string)
	if b, _ := a["full"].(bool); b {
		return fmt.Sprintf("term_read[%s] (full scrollback)", id)
	}
	if n, ok := renderIntField(a, "lines"); ok && n > 0 {
		return fmt.Sprintf("term_read[%s] (last %d lines)", id, n)
	}
	return fmt.Sprintf("term_read[%s]", id)
}

func renderTermWait(a map[string]any) string {
	id, _ := a["id"].(string)
	s := fmt.Sprintf("term_wait[%s]", id)
	if p, _ := a["pattern"].(string); p != "" {
		s += " pattern=" + p
	}
	if n, ok := renderIntField(a, "idle_secs"); ok && n > 0 {
		s += fmt.Sprintf(" idle=%ds", n)
	}
	return s
}

func renderTermKeys(a map[string]any) string {
	id, _ := a["id"].(string)
	keys, _ := a["keys"].(string)
	s := fmt.Sprintf("term_keys[%s]: %s", id, keys)
	if b, _ := a["literal"].(bool); b {
		s += "  (literal)"
	}
	if b, _ := a["enter"].(bool); b {
		s += "  +Enter"
	}
	return s
}

func renderTermClose(a map[string]any) string {
	id, _ := a["id"].(string)
	return fmt.Sprintf("term_close[%s]", id)
}

func renderBrowserOpen(a map[string]any) string {
	u, _ := a["url"].(string)
	return fmt.Sprintf("browser open %s", u)
}

func renderBrowserSnapshot(a map[string]any) string {
	var parts []string
	if io, ok := a["interactive_only"].(bool); ok && !io {
		parts = append(parts, "interactive_only=false")
	}
	if sel, _ := a["selector"].(string); sel != "" {
		parts = append(parts, "selector="+sel)
	}
	if len(parts) > 0 {
		return "browser snapshot " + strings.Join(parts, " ")
	}
	return "browser snapshot"
}

func renderBrowserInteract(a map[string]any) string {
	act, _ := a["action"].(string)
	ref, _ := a["ref"].(string)
	if ref == "" {
		ref, _ = a["element"].(string)
	}
	val, _ := a["value"].(string)
	if val == "" {
		val, _ = a["text"].(string)
	}
	if val == "" {
		val, _ = a["key"].(string)
	}
	if ref == "" {
		ref, _ = a["selector"].(string)
	}
	if ref == "" && a["x"] != nil && a["y"] != nil {
		return fmt.Sprintf("browser %s at (%v, %v)", act, a["x"], a["y"])
	}
	if val != "" && ref != "" {
		return fmt.Sprintf("browser %s %s %q", act, ref, val)
	}
	if val != "" {
		return fmt.Sprintf("browser %s %q", act, val)
	}
	if ref != "" {
		return fmt.Sprintf("browser %s %s", act, ref)
	}
	return fmt.Sprintf("browser %s", act)
}

func renderBrowserEval(a map[string]any) string {
	script, _ := a["script"].(string)
	if script == "" {
		script, _ = a["expression"].(string)
	}
	if script == "" {
		script, _ = a["code"].(string)
	}
	return fmt.Sprintf("browser eval %q", script)
}

func renderBrowserScreenshot(a map[string]any) string {
	out, _ := a["output_file"].(string)
	if out == "" {
		out, _ = a["path"].(string)
	}
	if out != "" {
		return fmt.Sprintf("browser screenshot -> %s", out)
	}
	return "browser screenshot"
}

func renderBrowserStorage(a map[string]any) string {
	act, _ := a["action"].(string)
	if act == "set_cookie" {
		name, _ := a["name"].(string)
		val, _ := a["value"].(string)
		return fmt.Sprintf("browser storage set_cookie %s=%q", name, val)
	}
	path, _ := a["path"].(string)
	if path != "" {
		return fmt.Sprintf("browser storage %s %s", act, path)
	}
	return fmt.Sprintf("browser storage %s", act)
}

func renderBrowserTabs(a map[string]any) string {
	act, _ := a["action"].(string)
	if id, ok := renderIntField(a, "tab_id"); ok {
		return fmt.Sprintf("browser tabs %s %d", act, id)
	}
	return fmt.Sprintf("browser tabs %s", act)
}

func renderBrowserLogs(a map[string]any) string {
	if flt, _ := a["filter"].(string); flt != "" {
		return fmt.Sprintf("browser logs filter=%s", flt)
	}
	return "browser logs"
}

func renderWebFetch(a map[string]any) string {
	url, _ := a["url"].(string)
	find, _ := a["find"].(string)
	offset, _ := renderIntField(a, "offset")
	return fmt.Sprintf("web_fetch url=%q offset=%d find=%q", url, offset, find)
}
