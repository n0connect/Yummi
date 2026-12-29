# Screenshot catalog

This directory holds documentation screenshots. Pages only embed a path once the real PNG exists at it, so published documentation never renders a broken image.

## How to add one

1. Bring the full stack up (`make start`) and get the UI into the state described below.
2. Capture at full resolution, then resize to **1280px wide** before saving (these render inline in Markdown, not full-bleed) — e.g. `sips -Z 1280 capture.png`.
3. Save as PNG at the exact path listed in the table.
4. Add the image reference to the named page only after verifying the capture contains no secrets or stale UI.

## Captured (2026-12-28)

The nine entries below are real captures from the current 7-tab UI (`[AGENT] [TERMINALS] [TRACE] | [DESKTOP] [LOGS] [GATEWAY] [HEALTH]`, watch-only Terminals tab, no Bash tab): `readme/hero-workspace.png` is a high-DPI light-theme capture (2000×1344) and the tab walkthroughs are 1280px wide. The task-history captures (`hero-agent-tab.png`, `agent-tab.png`, `trace-tab.png`) show a completed run against the two-stage CVE lab (`198.51.100.10`, CVE-2021-41773 RCE + SUID-python3 privesc, both flags).

| Path | Referenced from | What's visible |
|---|---|---|
| `readme/hero-workspace.png` | [README.md](../../../README.md) | The Agent tab's empty-state workspace: quick-start launchers (Bug Bounty Recon, Web Pentest), prompt suggestions, and the goal composer with approval mode, web-search toggle, and context meter |
| `readme/hero-agent-tab.png` | [agent/overview.md](../../agent/overview.md) | The completed Task Summary card: status pill, step count, executive summary, CVE tag, and copyable captured flags |
| `usage-guide/agent-tab.png` | [usage-guide.md § Agent](../../usage-guide.md#tab-agent) | Task thread: operator goal, 5-step task tracker card with live feed and findings claims, and plain-language step narration |
| `usage-guide/terminals-tab.png` | [usage-guide.md § Terminals](../../usage-guide.md#tab-terminals) | The watch-only Terminals tab (empty state when no live agent tmux session is currently open) |
| `usage-guide/trace-tab.png` | [usage-guide.md § Trace](../../usage-guide.md#tab-trace) | Runtime status (`eino · native tool loop`, 102 approved skills), Activity timeline (`◆`, `◇`, `›`, `✓`), Findings filters, ASM tree, Program Scope Rules + classifier, Learned tactics, Persistent memory, Skills, and Pending skill drafts |
| `usage-guide/desktop-tab.png` | [usage-guide.md § Desktop](../../usage-guide.md#tab-desktop) | The connected XFCE desktop: Burp Suite, Wireshark, SecLists, ExploitDB, Metasploit Console, PayloadsAllTheThings, Firefox ESR |
| `usage-guide/logs-tab.png` | [usage-guide.md § Logs](../../usage-guide.md#tab-logs) | The live SSE debug log stream with severity filters (`ALL`, `DEBUG`, `INFO`, `WARN`, `ERROR`) and line count |
| `usage-guide/gateway-tab.png` | [usage-guide.md § Gateway](../../usage-guide.md#tab-gateway), [security-model.md § Egress modes](../../security-model.md#egress-modes) | Kernel enforcement status, the egress-mode switch (`Block All`), Hostname Policy, and the Active Rules table |
| `usage-guide/health-tab.png` | [usage-guide.md § Health](../../usage-guide.md#tab-health) | Time-series charts (Go memory, Ollama latency, goroutine count) and live Service status (Sandbox, Gateway, Orchestrator, Conductor, Docker) |

## Still needed

| Path | Referenced from | What must be visible |
|---|---|---|
| `usage-guide/command-approval.png` | [usage-guide.md § Approval flows](../../usage-guide.md#approval-flows) | The command-approval prompt (`DecisionCard`): command text, rationale, risk level, approve/deny — `ask_permission` mode |
| `usage-guide/threat-scan-hold.png` | [usage-guide.md § Approval flows](../../usage-guide.md#approval-flows) | A threat-scan hold (`output_release` decision): the flagged output banner, preview excerpt, and the approve/reject controls offered by the current UI |
| `usage-guide/egress-approval.png` | [usage-guide.md § Approval flows](../../usage-guide.md#approval-flows) | An `ask_every_time` egress approval prompt for a new destination |
| `installation/doctor-healthy.png` | [installation.md § Verification and diagnostics](../../installation.md#verifying) | Terminal output of `make doctor` ending in a healthy summary |
| `security-model/gateway-audit-rules.png` | [security-model.md § Rule Provenance and Precedence](../../security-model.md#rule-sources) | The Gateway tab's **Audit** sub-view specifically, showing hash-chained rows (rule added, rule removed, `hostname_blocked`) |
| `agent/pending-skill-approval.png` | [skills-and-subagents.md § Generated playbooks](../../agent/skills-and-subagents.md#auto-skill) | The Trace tab's Pending skill drafts card expanded with approve/reject controls visible |

Six planned captures remain listed here (plus an active-session capture for `usage-guide/terminals-tab.png` when a live agent tmux session is running). None of the nine captured screenshots yet show an interactive `ask_permission` approval prompt — that decision family (`command-approval`, `threat-scan-hold`, `egress-approval`) is the highest-value remaining capture gap.
