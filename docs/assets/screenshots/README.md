# Screenshot catalog

This directory holds documentation screenshots. Pages only embed a path once the real PNG exists at it, so published documentation never renders a broken image.

## How to add one

1. Bring the full stack up (`make start`) and get the UI into the state described below.
2. Capture at full resolution, then resize to **1280px wide** before saving (these render inline in Markdown, not full-bleed) — e.g. `sips -Z 1280 capture.png`.
3. Save as PNG at the exact path listed in the table.
4. Add the image reference to the named page only after verifying the capture contains no secrets or stale UI.

## Captured (2027-01-01)

Real captures of the 7-tab UI, operator approval cards, and `make doctor` output. `readme/hero-workspace.png` is a light-theme capture of 2000×1344; `installation/doctor-healthy.png` is 1280×500; all other captures are 1280×800 dark-theme captures. The task captures show a recorded lab run from 2026-12-29.

| Path | Referenced from | What's visible |
|---|---|---|
| `readme/hero-workspace.png` | [README.md](../../../README.md) | The Agent tab's empty-state workspace: quick-start launchers (Bug Bounty Recon, Web Pentest), prompt suggestions, and the goal composer with approval mode, web-search toggle, and context meter |
| `readme/hero-agent-tab.png` | [agent/overview.md](../../agent/overview.md) | The end of the Task Summary card and its findings, marked verified or candidate |
| `usage-guide/agent-tab.png` | [usage-guide.md § Agent](../../usage-guide.md#tab-agent) | The operator goal and the task tracker card: status, step counter, live feed and summary |
| `usage-guide/terminals-tab.png` | [usage-guide.md § Terminals](../../usage-guide.md#tab-terminals) | The populated watch-only Terminals tab showing active agent tmux sessions (`recon-shell`, `http-listener`), `Read-only` badge, `Following live` toggle, and live command output |
| `usage-guide/trace-tab.png` | [usage-guide.md § Trace](../../usage-guide.md#tab-trace) | Runtime status (`eino · native tool loop`, 102 approved skills), Activity timeline (`◆`, `◇`, `›`, `✓`), Findings filters, ASM tree, Program Scope Rules + classifier, Learned tactics, Persistent memory, Skills, and Pending skill drafts |
| `usage-guide/desktop-tab.png` | [usage-guide.md § Desktop](../../usage-guide.md#tab-desktop) | The connected XFCE desktop: Burp Suite, Wireshark, SecLists, ExploitDB, Metasploit Console, PayloadsAllTheThings, Firefox ESR |
| `usage-guide/logs-tab.png` | [usage-guide.md § Logs](../../usage-guide.md#tab-logs) | The live SSE debug log stream with severity filters (`ALL`, `DEBUG`, `INFO`, `WARN`, `ERROR`) and line count |
| `usage-guide/gateway-tab.png` | [usage-guide.md § Gateway](../../usage-guide.md#tab-gateway), [security-model.md § Egress modes](../../security-model.md#egress-modes) | Kernel enforcement status, the egress-mode switch (`Block All`), Hostname Policy, and the Active Rules table |
| `usage-guide/health-tab.png` | [usage-guide.md § Health](../../usage-guide.md#tab-health) | Fresh 2027-01-01 capture: time-series charts (Go memory, Ollama latency, goroutine count) and live Service status (`Healthy` across Sandbox, Gateway, Orchestrator, Conductor `cloud · nvidia/nemotron-3.5-lightning:free`, and Docker) |
| `usage-guide/command-approval.png` | [usage-guide.md § Approval flows](../../usage-guide.md#approval-flows) | The command-approval prompt (`DecisionCard`): `LOW` risk badge, command text (`nmap -sV -p 80,443 203.0.113.10`), rationale, and `Run`/`Deny` actions in `ask_permission` mode |
| `usage-guide/egress-approval.png` | [usage-guide.md § Approval flows](../../usage-guide.md#approval-flows) | An `ask_every_time` egress approval prompt (`DecisionCard`) holding `203.0.113.10` with `Allow 203.0.113.10`/`Deny` actions |
| `usage-guide/threat-scan-hold.png` | [usage-guide.md § Approval flows](../../usage-guide.md#approval-flows) | A threat-scan hold (`output_release` `DecisionCard`): flagged output banner, matched prompt-injection rules, HTTP response preview excerpt, and `Show output to model`/`Keep from model` controls |
| `installation/doctor-healthy.png` | [installation.md § Verification and diagnostics](../../installation.md#verifying) | Terminal output of `make doctor` ending in `doctor: healthy` |
| `security-model/gateway-audit-rules.png` | [security-model.md § Rule Provenance and Precedence](../../security-model.md#rule-sources) | The audit log of the Gateway tab: rule added, rule removed, `hostname_blocked`, chain verified |
| `agent/pending-skill-approval.png` | [skills-and-subagents.md § Generated playbooks](../../agent/skills-and-subagents.md#auto-skill) | The Trace tab's Pending skill drafts card expanded with approve/reject controls visible |

All documented screenshots in this catalog are captured and verified.
