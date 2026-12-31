[Back to Project README](../../README.md) · [Docs index](../README.md) · [Agent overview](overview.md)

# Sandbox execution and MCP tooling

Task commands and approved chat proposals enter `execution.Store`; the executor selects shell execution or a structured MCP call. Agent code never executes a process on the developer machine. The operator `/api/v1/sandbox/exec` endpoint directly uses the same scoped shell executor without creating an agent task or execution-store record.

## Execution pipeline <a id="pipeline"></a>

```text
Agent task / approved chat proposal
  -> execution.Store.Enqueue
  -> executor.ProcessFunc
     -> shell: RunScopedCommandStream -> sandbox.Bridge.ExecStream
     -> MCP: processMCP -> sandboxmcp.Client.CallTool
  -> Docker broker -> sandbox UID/GID 1000:1000
```

The shell bridge invokes `/bin/bash -lc` inside the configured sandbox. The MCP client opens a persistent `docker exec -i --user 1000:1000 ... /usr/local/bin/yummi-sandbox-mcp` transport. Its lifetime outlasts individual call contexts and it closes at orchestrator shutdown. The constrained broker permits only the configured sandbox and user; it is not a general Docker API.

## Gateway decisions <a id="execution-flow"></a>

For shell targets, `scope.ExtractTargets` feeds hostname-policy checks and IP resolution, then gateway egress checks. It also reads the commands of nested shells, such as `bash -ec '…'`, `eval` and here-documents, and searches all that the other programs on a line hold when it also starts a shell, because their output may end there. That is deliberately strict: next to a shell, a foreign host in a header or a message counts as a target too. A name that exists only while the command runs (a variable, command output, a script file from an earlier command, an encoded payload) is not seen, nor is a bare host name inside code of another language, unless that code is an argument next to a shell. Where clients disagree about the host of a URL, as in `http://a\@b`, a shell command is checked for every name in it, and a tool call is refused; the packet filter alone decides about its address. Every extracted target has to pass, and so does every address a name resolves to: one address that needs an approval holds the execution, even next to an allowed one. The executor opens no rules; an `allow` verdict means the packet filter already lets the target through. A block returns `ErrOutOfScope`; a `needs_approval` verdict holds the execution in `awaiting_egress_approval`. Operator resolution opens the held addresses for one hour (not extended by use) and requeues the execution. Gateway availability fails closed where a network decision is required.

For MCP, the shared tool table (`shared/toolspec`) names the target field (required or optional, e.g., `browser_tabs` checks `url` only when supplied on `action=new`) and builds the command line that both the approval shows and the sandbox runs. A target-bearing call goes through the same check (`checkToolScope`); other calls dispatch directly into sandbox-MCP. **No target field does not mean no network activity.** Terminal commands, in-page browser actions, file-driven tools and research may initiate connections without an orchestrator-extracted target. The gateway's packet policy remains authoritative for forwarded egress; the browser proxy and research client also apply their sandbox policy checks. Local/same-subnet traffic is outside that FORWARD boundary.

Research `web_search`/`web_fetch` return typed pinned-IP approval requests from their sandbox policy client. `processMCP` translates these into the same execution egress hold. Research tools never mutate gateway rules themselves.

## Discover the installed tools <a id="mcp-tools"></a>

Use MCP `tools/list` through the installed sandbox transport for current names, input schemas and descriptions. `sandbox-mcp/tools.go:registerTools` registers typed wrappers, the extended tool catalog, consolidation/passive recon utilities, terminals, browsers, research, and external MCP bridges (REA and Burp Suite). A hardcoded tool count can drift from both source and the running image.

| Family | Examples / reference |
|---|---|
| Typed wrappers | `nmap_scan`, `whatweb_scan`, `curl_probe`, `gobuster_dir`, `ffuf_fuzz`, `nikto_scan` |
| Extended pentest wrappers | `shared/toolspec/scan.go`; names such as `sqlmap_scan`, `nuclei_scan`, `httpx_probe` |
| Utilities | `consolidate_hosts` merges host lists; `passive_recon_batch` invokes configured recon binaries concurrently |
| Persistent tmux | `term_open`, `term_run`, `term_read`, `term_wait`, `term_keys`, `term_list`, `term_close` |
| Chromium | [Browser automation](browser-automation.md) |
| Public research | `web_search`, `web_fetch`; [configuration and limits](web-research.md) |
| REA & Burp bridges | `rea_list_tools`, `rea_call_tool` (pass-through to `rea --mcp`); `burp_list_tools`, `burp_call_tool` (pass-through to PortSwigger's `mcp-proxy-all.jar` after one-time Desktop Extensions-tab load) |

`search_pentest_tools` and `run_pentest_tool` are Eino-side discovery/dispatch tools, not names to assume the sandbox MCP server registers. Eino can also wrap discovered schemas natively. Its `run_command` fallback is orchestrator-side and still dispatches to the sandbox.

## Persistent terminals <a id="tier-4"></a>

`term_open` creates a sandbox tmux session, waits for its first prompt and returns an `id`. The shell prints no greeting and uses a prompt on one line. Pass that `id` to subsequent calls. `term_run` defaults to waiting for completion; `wait=false` returns after starting a listener or other long-running command. `term_read` reads screen/scrollback; `term_wait` waits for a pattern or idle interval; `term_keys` sends text/keys; `term_list` returns structured session metadata (`StructuredContent` `{terminals: [{id, label, windows, size, created}]}`) alongside text; `term_close` kills the selected session. Discover the exact schema and timeout bounds before automating them.

Only the command itself is typed into a session, so nothing of Yummi's shows on the screen, in the shell history or on a target. How `term_run` learns that a command is over (`sandbox-mcp/terminal_run.go`):

| What the session shows | Result |
|---|---|
| Its own shell prompts again and has read everything typed. The shell reports this to tmux beside the screen. | `completed (exit=N)` |
| A program with its own prompt (a REPL, SSH, a caught shell) shows that prompt again. | Output, without an exit status. Ask that shell with `echo $?`. |
| The cursor stands behind text and nothing moves: a question, a password, an open quote. | Says that input is wanted, after 3 seconds, or 10 when the command itself started the program. |
| A program without a prompt (a raw connection) goes quiet for 10 seconds (`askWindow`). | Output so far, and that the end cannot be seen. |
| None of these before `timeout_secs`. | `still running`, with the output so far. |

Terminal-session tools share the execution approval path, but their target-free catalog entry is not a network exemption. Running `term_run` can initiate arbitrary sandbox traffic subject to gateway packet policy.

## Argument and output boundaries <a id="argv-safety"></a>

Typed pentest wrappers build direct argv slices, avoiding shell interpretation of argument metacharacters. The generic shell bridge and terminal command tools intentionally interpret shell commands; tool-specific languages and flags still have their own semantics. A display command is an audit label, not a safe substitute for the actual structured arguments.

Shell execution defaults to a ten-minute bridge timeout (`YUMMI_SANDBOX_EXEC_TIMEOUT`); the agent loop waits 30 seconds longer than that for the result. The bridge caps captured stdout/stderr at 1 MiB per stream. Typed MCP tools have their own command/time limits; persistent sessions have separate lifecycles. Shell execution can publish incremental `execution.output` chunks plus elapsed-time heartbeats. Completed bounded output remains in the execution record; chunks are live-only and are not replayed on reconnect.

## Runtime and workbench <a id="container-constraints"></a>

Sandbox-MCP requires Linux Docker, UID 1000, the Docker marker and the installed sandbox binary before startup, process capture, tmux or browser launch. Chromium discovery is restricted to `/usr/bin/chromium`; no developer browser fallback is permitted. Run tests/builds using [Docker confinement](sandbox-confinement.md), including `make _test-sandbox-mcp`; never run its Go tests on the host.

The unified sandbox provides XFCE/noVNC, tmux, installed engagement tools, a writable workbench and `/workspace` mounts. `/etc/yummi/pwnbox.md` is the on-box inventory and usage reference; source is `sandbox/pwnbox.md`. Wordlist environment variables come from `/etc/profile.d/yummi-pwnbox.sh` for login shells. Exact tools and mounted assets depend on the built image and Compose configuration.

Source: `orchestrator/internal/executor/executor.go`, `internal/sandbox/bridge.go`, `internal/sandboxmcp/client.go`, `shared/toolspec/`, `sandbox-mcp/tools.go`, `capture.go`, `terminal.go`, `terminal_run.go`, `rea.go`, `burp_bridge.go` and `confinement.go`.
