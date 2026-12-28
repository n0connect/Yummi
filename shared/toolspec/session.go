package toolspec

// session.go holds the tools that act on something that stays open between calls: the
// browser and the terminals.

var sessionTools = []Tool{
	tool[BrowserSessionArgs]("browser_session", "",
		"Read actual browser mode and isolated active session, or reset all browser sessions before changing headless/full mode."),
	tool[BrowserOpenArgs]("browser_open", "url",
		"Navigate to a URL with Chromium. Automatically extracts page title, initial @eN accessibility snapshot, and supports custom HTTP request headers."),
	tool[BrowserSnapshotArgs]("browser_snapshot", "",
		"Capture a compact Accessibility Tree snapshot of the current page with @eN element references (~200-400 tokens), traversing shadow DOM and iframes."),
	tool[BrowserInteractArgs]("browser_interact", "",
		"Interact with an element or viewport: click, fill, type, select, press a key, hover, upload, scroll, drag, or wait. The action field lists every action."),
	tool[BrowserEvalArgs]("browser_eval", "",
		"Evaluate arbitrary JavaScript in the page context. Essential for DOM XSS, checking window variables, or triggering events."),
	tool[BrowserScreenshotArgs]("browser_screenshot", "",
		"Capture a screenshot of the current page to /home/pentester/work/, with optional Set-of-Marks numbered @eN badge overlay."),
	tool[BrowserStorageArgs]("browser_storage", "",
		"Inspect/save/load browser cookies, localStorage, and sessionStorage, or set a cookie. Enables saving login state to share with sqlmap/ffuf or clearing sessions."),
	tool[BrowserTabsArgs]("browser_tabs", "url",
		"Manage multiple browser tabs: list open tabs, open a new tab, switch tabs, or close tabs."),
	tool[BrowserLogsArgs]("browser_logs", "",
		"Retrieve captured browser console logs (console.log, console.error) and network traffic (requests, errors, APIs)."),
	tool[TermOpenArgs]("term_open", "",
		"Open a new persistent terminal (tmux) session and return its id. Sessions survive across tool calls and keep shell state (cwd, env, background jobs); open as many as you need (e.g. one to drive the target, one to serve a payload). Use this instead of run_command whenever state has to persist, or for a long-running or interactive process. This is your most stable way to hold onto ANY foothold: the instant you get code execution on a target (a one-shot command injection, a webshell, a reverse/bind shell), open a session HERE for it immediately — a one-shot exploit is not persistent access by itself. IMPORTANT: a plain command you run yourself (outside a session, or in a session you never connected to the target) always executes in YOUR OWN sandbox — it has no connection to any target, regardless of what an earlier command did. If you're ever unsure which machine you're commanding, check id/hostname through the SAME channel that gave you the target's execution, not with a bare command."),
	tool[TermRunArgs]("term_run", "",
		"Type a command into a session. wait=true (default) blocks for the result and returns exit code + output, or says that the program wants input (answer with term_keys). Inside another program or a target's shell there is no exit code: run echo $? there if you need it. wait=false fires and returns immediately for interactive/long-running commands (VPN, listeners, http.server, msfconsole): observe those with term_wait/term_read and drive them with term_keys. Only a command run inside a session actually connected to a target (a caught reverse shell, an SSH session, a webshell you're driving through repeated calls in this SAME session) lands on that target — a session that's just your own sandbox shell runs locally like any other command."),
	tool[TermReadArgs]("term_read", "",
		"Read a session's current screen/scrollback (the tail by default). Use to inspect a fire-and-return command's progress."),
	tool[TermWaitArgs]("term_wait", "",
		"Block until a session's output matches a pattern (e.g. 'password:', 'yes/no') or has been idle for idle_secs. This is how you 'watch' an interactive/long command instead of a human staring at the screen."),
	tool[TermKeysArgs]("term_keys", "",
		"Send raw keys or input to a session — answer a prompt, interrupt with Ctrl-C, navigate a menu, or type into an interactive program. NOT for an ordinary command: use term_run instead, which always executes what you send and tells you when it finished. Return is NEVER pressed automatically — set the enter field to true to execute the line, or the text just sits typed on the pane and the NEXT term_keys call lands right after it on the SAME unexecuted line, silently concatenating both into one garbled command."),
	tool[struct{}]("term_list", "",
		"List open terminal sessions with size and label."),
	tool[TermIDArg]("term_close", "",
		"Close (kill) a terminal session."),
}

type BrowserOpenArgs struct {
	URL       string            `json:"url,omitempty" jsonschema:"the target URL to navigate to (e.g. http://172.20.0.5/login)" model:"required"`
	Target    string            `json:"target,omitempty" jsonschema:"alias for url" model:"-"`
	URI       string            `json:"uri,omitempty" jsonschema:"alias for url" model:"-"`
	WaitUntil string            `json:"wait_until,omitempty" jsonschema:"optional wait strategy: load (default), networkidle (for SPAs), domcontentloaded"`
	WaitMs    int               `json:"wait_ms,omitempty" jsonschema:"optional additional wait in milliseconds after page load (0-10000); useful for SPAs that animate content in after the load event"`
	Session   string            `json:"session,omitempty" jsonschema:"optional isolated session label (default: default)"`
	Headers   map[string]string `json:"headers,omitempty" jsonschema:"optional custom HTTP request headers (e.g. Authorization: Bearer <token>, X-Forwarded-For: 127.0.0.1)"`
	Headless  *bool             `json:"headless,omitempty" jsonschema:"optional headless override: true for background headless, false for visual desktop display"`
}

type BrowserSnapshotArgs struct {
	InteractiveOnly *bool  `json:"interactive_only,omitempty" jsonschema:"filter to interactive elements only (buttons, inputs, links) to keep token count ultra-low (~200-400 tokens, default: true)"`
	Full            bool   `json:"full,omitempty" jsonschema:"capture full document tree (alias for interactive_only=false)" model:"-"`
	Compact         *bool  `json:"compact,omitempty" jsonschema:"strip empty structural containers (default: true)"`
	Depth           int    `json:"depth,omitempty" jsonschema:"max tree depth (default: 4)"`
	Selector        string `json:"selector,omitempty" jsonschema:"optional CSS selector to scope the snapshot (e.g. '#login-form')"`
}

type BrowserInteractArgs struct {
	Action       string  `json:"action" jsonschema:"interaction action: click, dblclick, right_click, context_menu, fill, type, select, check, uncheck, press, hover, upload, scroll, scroll_to, click_at, move_to, drag_and_drop, set_viewport, clipboard_read, clipboard_write, wait_for_selector, wait"`
	Ref          string  `json:"ref,omitempty" jsonschema:"target element reference from snapshot, e.g. @e1, @e2 (preferred for accuracy)"`
	Element      string  `json:"element,omitempty" jsonschema:"alias for ref" model:"-"`
	Target       string  `json:"target,omitempty" jsonschema:"alias for ref or selector" model:"-"`
	Selector     string  `json:"selector,omitempty" jsonschema:"fallback CSS selector if ref is not used"`
	Value        string  `json:"value,omitempty" jsonschema:"value to type/fill, select option, key to press (Enter, Tab, Escape), or absolute file path to upload"`
	Text         string  `json:"text,omitempty" jsonschema:"alias for value in fill/type" model:"-"`
	Val          string  `json:"val,omitempty" jsonschema:"alias for value in fill/type" model:"-"`
	Key          string  `json:"key,omitempty" jsonschema:"alias for value in press" model:"-"`
	ScrollDir    string  `json:"scroll_dir,omitempty" jsonschema:"scroll direction for action=scroll: up, down"`
	ScrollAmount int     `json:"scroll_amount,omitempty" jsonschema:"pixels to scroll (default: 500)"`
	X            float64 `json:"x,omitempty" jsonschema:"viewport X coordinate for click_at, move_to, drag start, or scroll_to"`
	Y            float64 `json:"y,omitempty" jsonschema:"viewport Y coordinate for click_at, move_to, drag start, or scroll_to"`
	ToX          float64 `json:"to_x,omitempty" jsonschema:"destination viewport X coordinate for drag_and_drop"`
	ToY          float64 `json:"to_y,omitempty" jsonschema:"destination viewport Y coordinate for drag_and_drop"`
	ToRef        string  `json:"to_ref,omitempty" jsonschema:"destination element ref for drag_and_drop, e.g. @e5"`
	ToElement    string  `json:"to_element,omitempty" jsonschema:"alias for to_ref" model:"-"`
	Width        int     `json:"width,omitempty" jsonschema:"viewport width for set_viewport (e.g. 1920 or 375 for mobile emulation)"`
	Height       int     `json:"height,omitempty" jsonschema:"viewport height for set_viewport (e.g. 1080 or 812 for mobile emulation)"`
	Duration     float64 `json:"duration,omitempty" jsonschema:"duration in seconds for wait or wait_for_selector timeout (default: 2s for wait, 5s for wait_for_selector)"`
}

type BrowserEvalArgs struct {
	Script     string `json:"script,omitempty" jsonschema:"JavaScript snippet to evaluate in the page context (e.g. document.title, window.__SECRET__, localStorage)" model:"required"`
	Expression string `json:"expression,omitempty" jsonschema:"alias for script" model:"-"`
	Code       string `json:"code,omitempty" jsonschema:"alias for script" model:"-"`
	JS         string `json:"js,omitempty" jsonschema:"alias for script" model:"-"`
}

type BrowserScreenshotArgs struct {
	FullPage   bool   `json:"full_page,omitempty" jsonschema:"capture full scroll height instead of current viewport"`
	Annotate   bool   `json:"annotate,omitempty" jsonschema:"render numbered Set-of-Marks labels matching snapshot @eN refs onto the screenshot"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path under /home/pentester/work/ to save screenshot PNG"`
	Path       string `json:"path,omitempty" jsonschema:"alias for output_file" model:"-"`
	Filename   string `json:"filename,omitempty" jsonschema:"alias for output_file" model:"-"`
	File       string `json:"file,omitempty" jsonschema:"alias for output_file" model:"-"`
}

type BrowserStorageArgs struct {
	Action string `json:"action" jsonschema:"storage action: get_cookies, get_storage, clear, save_state, load_state, set_cookie"`
	Path   string `json:"path,omitempty" jsonschema:"absolute path for save_state or load_state (e.g. /home/pentester/work/session.json)"`
	Name   string `json:"name,omitempty" jsonschema:"cookie name for set_cookie"`
	Value  string `json:"value,omitempty" jsonschema:"cookie value for set_cookie"`
	Domain string `json:"domain,omitempty" jsonschema:"optional cookie domain for set_cookie"`
}

type BrowserTabsArgs struct {
	Action string `json:"action" jsonschema:"tab action: list, new, switch, close"`
	TabID  int    `json:"tab_id,omitempty" jsonschema:"tab index to switch to or close (1-based)"`
	URL    string `json:"url,omitempty" jsonschema:"optional URL to open when action=new"`
}

type BrowserLogsArgs struct {
	Filter string `json:"filter,omitempty" jsonschema:"optional filter for log messages: all, console, network, error, dialog"`
	Clear  bool   `json:"clear,omitempty" jsonschema:"clear buffered logs after reading"`
}

type BrowserSessionArgs struct {
	Action string `json:"action" jsonschema:"status or reset (reset closes all tabs and isolated sessions)"`
}

type TermOpenArgs struct {
	Label string `json:"label,omitempty" jsonschema:"optional human-readable name/id for the session, e.g. 'target-shell' (letters, digits, _ and -). Auto-generated when omitted."`
	Cols  int    `json:"cols,omitempty" jsonschema:"optional terminal width in columns (default 200)"`
	Rows  int    `json:"rows,omitempty" jsonschema:"optional terminal height in rows (default 50)"`
}

type TermRunArgs struct {
	ID          string `json:"id" jsonschema:"session id returned by term_open"`
	Command     string `json:"command" jsonschema:"shell command line to type into the session (interpreted by the in-pane shell; pipes, &&, redirection all work)"`
	Wait        *bool  `json:"wait,omitempty" jsonschema:"true (default): block until the command finishes and return its output+exit code. false: fire-and-return for interactive or long-running commands (VPN, listeners, servers) — then use term_wait/term_read."`
	TimeoutSecs int    `json:"timeout_secs,omitempty" jsonschema:"max seconds to wait when wait=true (default 30, max 1800); raise it for a slow scan or use wait=false"`
}

type TermReadArgs struct {
	ID    string `json:"id" jsonschema:"session id returned by term_open"`
	Lines int    `json:"lines,omitempty" jsonschema:"how many trailing lines to return (default 200)"`
	Full  bool   `json:"full,omitempty" jsonschema:"return the entire scrollback instead of just the tail"`
	Color bool   `json:"color,omitempty" jsonschema:"operator UI only: include ANSI color escape sequences via tmux capture-pane -e. Omit for model reads." model:"-"`
}

type TermWaitArgs struct {
	ID          string `json:"id" jsonschema:"session id returned by term_open"`
	Pattern     string `json:"pattern,omitempty" jsonschema:"optional regular expression; return as soon as the pane tail matches it (e.g. 'password:' or 'yes/no')"`
	IdleSecs    int    `json:"idle_secs,omitempty" jsonschema:"optional: return once the pane has not changed for this many seconds (detects a command that finished/settled)"`
	TimeoutSecs int    `json:"timeout_secs,omitempty" jsonschema:"max seconds to wait (default 30, max 1800)"`
}

type TermKeysArgs struct {
	ID      string `json:"id" jsonschema:"session id returned by term_open"`
	Keys    string `json:"keys" jsonschema:"keys or input to send. Supports tmux key names (e.g. 'C-c', 'Up', 'Tab') as well as literal text. Spaces, quotes, and punctuation are fully preserved. Do not rely on embedding the word 'Enter' here — use the enter field instead."`
	Literal bool   `json:"literal,omitempty" jsonschema:"force sending keys strictly as literal characters without interpreting any tmux key names"`
	Enter   bool   `json:"enter,omitempty" jsonschema:"set true to press Return after sending — REQUIRED if you want this line to actually execute. Omitted/false leaves the text sitting unexecuted on the pane, and the next term_keys call lands right after it on the SAME line."`
}

type TermIDArg struct {
	ID string `json:"id" jsonschema:"session id returned by term_open"`
}
