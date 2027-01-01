[Back to Project README](../README.md) · [Documentation Index](README.md)

# System Architecture

Yummi operates across **five runtime components** organized within **Go, Rust, and Node/React build ecosystems**, with an optional Python LangGraph runtime. This document details component responsibilities, process isolation, network boundaries, execution pipelines, and data flows.

Core Invariant: **The LLM proposes actions; deterministic software controls approval, target validation, command execution, and network policy.**

![The trust boundary: the operator talks to the orchestrator, which runs approved commands in the sandbox through the Docker broker and asks the gateway over IPC; the gateway's nftables rules are the only way from the sandbox to the external network](assets/architecture.svg)

---

## Table of Contents

- [Component Topology](#the-five-components)
- [Control Plane & Execution Channels](#control-channels)
- [Attack Surface Management & Web Pentest Engine](#redteam-architecture)
- [Process Isolation & Security Boundaries](#why-separate-processes)
- [Network Topology & Routing](#network-topology)
- [Data Flows](#data-flows)
  - [Single Command Execution](#flow-single-command)
  - [Autonomous Agent Task Execution](#flow-agentic-task)
  - [Sub-Agent Delegation Fan-Out](#flow-delegation)
  - [Evidence of Findings](#flow-evidence)
  - [Proxy & Traffic Ingestion Bridge](#flow-proxy)
- [Ecosystem Organization & Modules](#build-ecosystems)
- [Non-Goals and Out-of-Scope Boundaries](#not-in-scope)

---

## Component Topology <a id="the-five-components"></a>

```text
+-----------------------------------------------------------------------------------+
|                                 OPERATOR WORKSPACE                                |
|                                                                                   |
|   +---------------------------------------------------------------------------+   |
|   |                        ui (React 18 + TypeScript SPA)                     |   |
|   |   Agent | Terminals | Trace | Desktop | Logs | Gateway | Health           |   |
|   +-------------------------------------+-------------------------------------+   |
|                                         | HTTP / REST (:3000 -> :9080)            |
|                                         | WebSocket (/ws/events, /ws/desktop)     |
+-----------------------------------------|-----------------------------------------+
                                          v
+-----------------------------------------------------------------------------------+
|                               ORCHESTRATOR SUBSTRATE                              |
|                                                                                   |
|   +---------------------------------------------------------------------------+   |
|   |                     orchestrator (Go Service :9080)                       |   |
|   |                                                                           |   |
|   |   +-------------------+  +--------------------+  +--------------------+   |   |
|   |   | Conductor Engine  |  | Eino Agent Engine  |  | Knowledge Store    |   |   |
|   |   | (Chat & Personas) |  | (Native Tool Loop) |  | (Memory, ASM, PoC) |   |   |
|   |   +---------+---------+  +---------+----------+  +---------+----------+   |   |
|   |             |                      |                       |              |   |
|   |             +----------------------+-----------------------+              |   |
|   |                                    v                                      |   |
|   |                     executor.RunScopedCommand                             |   |
|   |                     (Target Extraction & Verification)                    |   |
|   +--------------------+--------------------------------+---------------------+   |
|                        |                                |                         |
+------------------------|--------------------------------|-------------------------+
                         | Unix IPC Socket                | docker exec (proxied)
                         v                                v
+---------------------------------------+  +----------------------------------------+
|           GATEWAY DAEMON              |  |            SANDBOX CONTAINER           |
|                                       |  |                                        |
|   +-------------------------------+   |  |   +--------------------------------+   |
|   | yummi-gateway (Rust)          |   |  |   | sandbox (Hardened Kali Linux)  |   |
|   |                               |   |  |   | UID 1000 (pentester user)      |   |
|   | - nftables FORWARD Rules      |   |  |   |                                |   |
|   | - Fail-Closed DROP Policy     |   |  |   | - Sandbox MCP & Pentest Tools |   |
|   | - Hostname / IP Scope Engine  |   |  |   | - tmux Terminal Sessions       |   |
|   | - SHA-256 Audit Hash Chain    |   |  |   | - Browser & Desktop (noVNC)    |   |
|   +---------------+---------------+   |  |   +----------------+---------------+   |
|                   |                   |  |                    |                   |
+-------------------|-------------------+  +--------------------|-------------------+
                    |                                           |
                    |  nftables FORWARD (Allow / Deny)          | Egress packets
                    +===========================================+
                                          |
                                          v (Target External Network)
```

---

## Control Plane & Execution Channels <a id="control-channels"></a>

Two separate channels control execution and routed traffic:

1. **Execution Channel (Control Plane)**:
   - The Go `orchestrator` issues command executions via the constrained `docker-proxy` broker on internal control `172.21.0.0/24`. The broker accepts the exact orchestrator peer, the configured sandbox container and UID/GID `1000:1000`; it tracks issued exec IDs and rejects lifecycle/other-container operations. Sandbox and gateway do not join this network.
   - One-shot shell commands execute as user (`UID 1000:1000`), in a fresh shell sharing the container filesystem and process namespace (`/bin/bash -lc`), a configurable timeout (10 minutes by default), and separate 1 MiB stdout/stderr capture limits. Persistent MCP terminal sessions have their own lifecycle and are not limited to that one-shot shell timeout.
2. **Network Channel (Data Plane)**:
   - The Rust `gateway` manages Linux kernel `FORWARD` rules in the `nftables` subsystem.
   - The sandbox has zero direct external interfaces; its default gateway routes strictly through the gateway daemon (`172.20.0.2`).
   - If the gateway daemon crashes or shuts down, the last committed kernel rules persist while its network namespace survives. Existing permissions, including `allow_all`, can therefore remain; a restart installs `block_all` before reopening IPC.

| Component | Language / Runtime | Primary Responsibility | Isolation & Enforcement Boundary |
|---|---|---|---|
| **orchestrator** | Go (`CGO_ENABLED=1`) | AI Conductor, Eino agent loop, REST/WebSocket API, execution pipeline, ASM, and reporting engine. | Drops all container capabilities and cannot modify gateway firewall rules directly. It joins the external bridge for model connectivity; the sandbox firewall does not constrain orchestrator-originated traffic. |
| **gateway** | Rust binary (`yummi-gateway`) | Installs fail-closed `nftables` FORWARD rules, evaluates egress scope, logs tamper-evident audit trail. | Isolated from LLM logic and direct command execution; manages network filter only. |
| **sandbox** | Kali Linux container (`yummi-pwnbox`) | Unified offensive operations workbench (MCP, browser, and terminal tools, Metasploit, Nishang, Kerbrute, OpenVPN) and graphical Desktop (`noVNC`/XFCE). | Default route points to gateway; off-subnet traffic crosses its FORWARD policy. Local/same-subnet traffic does not. |
| **docker-proxy** | Go broker (`orchestrator/cmd/docker-proxy`) | Filters Docker API requests from orchestrator to host daemon. | Restricts API access to container exec and inspect; container lifecycle mutations are blocked. |
| **ui** | React 18 + TypeScript (nginx) | Web operator interface; proxies `/api` and `/ws` to orchestrator. | Joins control and UI-only ingress bridges; proxies operator requests to orchestrator. It does not join the sandbox network. |

---

## Attack Surface Management & Web Pentest Engine <a id="redteam-architecture"></a>

Yummi includes a dedicated offensive security and bug bounty substrate:

```text
+-----------------------------------------------------------------------------------+
|                        ATTACK SURFACE & RECONNAISSANCE MATRIX                     |
|                                                                                   |
|   Root Target (e.g., example.com)                                                 |
|     |                                                                             |
|     +---> Subdomains (api.example.com, auth.example.com, vault.example.com)      |
|     |       |                                                                     |
|     |       +---> IP Addresses & Open Ports (10.0.0.5:80, 10.0.0.5:443)           |
|     |               |                                                             |
|     |               +---> HTTP Endpoints (GET /v1/users, POST /v1/auth/login)     |
|     |                       |                                                     |
|     |                       +---> Parameters (?id=1001, ?debug=true, ?token=...)  |
|     |                               |                                             |
|     |                               +---> Discovered Secrets & Cloud Storage      |
+-----------------------------------------------------------------------------------+
```

### Key Subsystems

- **Sandbox-resident MCP tools (`sandbox-mcp`)**: typed pentest wrappers, cataloged tools, recon utilities, persistent tmux terminals, Chromium automation, and sandbox-only `web_search` / `web_fetch`. Discover actual schemas through MCP `tools/list`; see [the tool reference](agent/sandbox-execution.md).
- **In-sandbox browser connection proxy (`sandbox-mcp/browser_proxy.go`)**: Chromium uses an ephemeral loopback HTTP proxy (standard `httputil.ReverseProxy` for HTTP/WS plus CONNECT tunneling for HTTPS). It checks non-loopback destination hostname policy before DNS/dial, and `browser_tabs` also scope-checks `url` when opening a new tab; gateway enforces IP packet policy. This guard applies to managed Chromium, not every arbitrary shell tool.
- **Evidence rule (`orchestrator/internal/agent/findings.go`)**: a finding is `verified` only when its quote stands in the output of a command that succeeded. Labels such as `dom_execution` or `oob_interaction` are guesses from words and patterns; Yummi does not run an independent callback collector.
- **Hierarchical Asset Tree Store**: SQLite-persisted graph indexing domains, subdomains, IPs, ports, endpoints, parameters, and metadata.
- **Program Scope Rules & Report Gate**: Session-level scope definitions (`program_scope_rules`) classify assets for reporting. They are distinct from gateway packet scope and do not themselves grant or revoke network access.
- **Multi-Format Report Generator**: Produces HackerOne Markdown, Bugcrowd VRT, Executive Management summaries, and JSON.
- **Two-Stage Exploitation Lab**: Built-in testbed container (`lab-target`, `198.51.100.10`) with Apache path-traversal RCE (CVE-2021-41773) and local SUID python privesc.
- **Proxy & Traffic Ingestion Bridge**: Accepts normalized flow JSON to create knowledge assets; integrations must supply that JSON explicitly.

---

## Process Isolation & Security Boundaries <a id="why-separate-processes"></a>

- Model actions pass through the execution store, approval controls, and gateway checks.
- Tool commands run as UID 1000 in the shared Kali container; file capabilities, root compromise, and escape remain relevant limits.
- Gateway enforces source-IP-based packet policy on forwarded traffic; it cannot filter same-subnet traffic it never sees.
- Gateway termination retains the last committed kernel rules while its namespace survives.
- Audit hashes provide tamper evidence for recorded fields/events, not a complete packet log or an authenticated external ledger.

---

## Network Topology & Routing <a id="network-topology"></a>

```text
yummi_internal (172.20.0.0/24, internal: true)
  |-- gateway         172.20.0.2   (Sandbox's routed egress)
  |-- orchestrator    172.20.0.3   (Read-only policy listener :9081)
  \-- sandbox         172.20.0.10  (Only attached to this network)

yummi_control (172.21.0.0/24, internal: true)
  |-- orchestrator    172.21.0.3   (Main API :9080, exact peer authorization)
  |-- ui              172.21.0.4   (Trusted operator proxy)
  \-- docker-proxy    172.21.0.5   (Constrained Docker broker)

yummi_ingress (172.22.0.0/24, normal bridge)
  \-- ui              172.22.0.4   (Only UI joins; bridge gateway .1)

yummi_external (Normal bridge): gateway and orchestrator only
Host 127.0.0.1:3000 and :9080 -> UI nginx :80 -> orchestrator :9080
No orchestrator host port is published.
```

The main API binds `0.0.0.0:9080` inside the container. Peer authorization
restricts operator requests to loopback and UI `172.21.0.4/32`, using the
socket address rather than caller-supplied forwarded headers. The private
`:9081` router exposes hostname policy and literal-IP egress decisions only;
it cannot approve commands, change modes or add rules.

nginx additionally checks local Host names and exact configured source peers.
In isolated OrbStack published-port checks, the host arrived as
`172.22.0.1`; the allow rule covers that exact address. The control bridge stays
internal; the separate UI-only normal ingress bridge makes loopback publishing
work without placing sandbox or broker on ingress.

`block_all` denies gateway-forwarded sandbox egress, including DNS and established
connections. The other modes retain an explicit gateway-routed UDP/53 (configured resolvers only)
exception after destination blocks. Every forwarded sandbox packet rechecks current
scope. In rules-only/ask mode, expiry/removal also blocks established flows that
depended on that approval and have no other matching allow. `allow_all` does not
require temporary approvals. Local and same-subnet traffic, including read-only
policy requests, does not traverse the gateway FORWARD chain.

This describes the checked-in Compose configuration. Source inspection does not
establish the network membership, image version, or egress mode of a running deployment.

---

## Data Flows <a id="data-flows"></a>

### Single Command Execution <a id="flow-single-command"></a>

```text
Operator / UI                Orchestrator                    Gateway Daemon             Sandbox Container
      |                            |                               |                            |
      |-- 1. POST /chat ---------->|                               |                            |
      |   "scan 10.0.0.5"          |   2. Conductor proposes locally |                            |
      |<-- 3. Proposal Prompt -----|                               |                            |
      |                            |                               |                            |
      |-- 4. POST /decisions/prop_<id> -->|                        |                            |
      |                            |-- 5. CheckHostname / Scope -->|                            |
      |                            |<-- 6. Verdict: "allow" -------|                            |
      |                            |                               | (Already open in nftables) |
      |                            |-- 7. docker exec (proxied) ------------------------------->|
      |                            |      "nmap -sV 10.0.0.5"      |                            | (Executes command)
      |                            |<-- 8. Command Output (Stdout/Stderr) ----------------------|
      |<-- 9. WS /ws/events -------|                               |                            |
```

The executor asks about every address of the target and opens nothing: `allow` means that the packet filter already lets it through. A blocked verdict fails the execution. `needs_approval` holds it for the operator; approval via `POST /api/v1/decisions/egress_<id>` opens a one-hour rule for the held addresses and requeues it. That hour starts with the approval and is not extended by use.

All operator gates — single-command proposals (`prop_*`), agent task command/output gates (`taskcmd_*`, `taskout_*`), execution egress/threat holds (`egress_*`, `execout_*`), and paused task questions/step budgets (`pause_*`, `budget_*`) — are projected through `GET /api/v1/sessions/{sessionID}/decisions` and resolved atomically via `POST /api/v1/decisions/{id}` (requiring `session_id`; coded errors `OR-DEC-001`..`OR-DEC-005`; WebSocket event `decision.changed`).

Single-command chat proposals enforce approval policy on the server using the
same `agent.NeedsApproval` rule as agent tasks: in `auto` mode every proposal is
queued directly by `HandleChat` and audited as actor `auto`, while
`ask_permission` proposals wait for explicit operator approval through
`/api/v1/decisions/{id}`.

### Autonomous Agent Task Execution <a id="flow-agentic-task"></a>

```text
model turn (Eino ADK native tool calling)
  +-> run_command / MCP tool -> pipeline (validate -> approve/hold -> execute -> threatscan -> observe)
  +-> handoff / remember / skill_view / update_plan / report_progress
  +-> ask_operator (pauses task) / finish (audited against goal parts + evidence verification)
```

Proactive Eino summarization compacts long runs at 80% of a known `ModelNumCtx`,
and top-level approval holds checkpoint via `tool.StatefulInterrupt` + `held_runs`
so pending decisions survive orchestrator restarts.
In `ask_permission` mode every command gates unless the per-task
`auto_approve_non_critical` override permits a low/medium-risk command;
destructive commands and flagged output wait in any case. `auto` has no gate at
all: see [Approvals in the task loop](agent/task-loop.md#pipeline). On a threat hold (`pending_approval_kind: "threat"`),
the task publishes a bounded, ANSI-stripped `pending_output_preview` centered
around the first matched rule alongside all matched rule IDs (`pending_threat_rule`,
`pending_threat_rules`, `pending_preview_truncated`).
Gateway egress approvals are independent; in `auto` they are given without a click. MCP arguments are frozen before
approval; callers must approve the exact proposal and structured arguments.

### Evidence of Findings <a id="flow-evidence"></a>

`agent.JudgeFindings` compares the quote of each claimed finding with the output
the tools of the run returned; see [the task loop](agent/task-loop.md#finding-verification).
A verdict is not a substitute for reproducing the finding.

### Proxy & Traffic Ingestion Bridge <a id="flow-proxy"></a>

The operator may submit normalized flow JSON through `POST /api/v1/proxy/inject`
or the TRACE UI. The bridge creates host/endpoint/query-parameter assets from
the supplied URL/method/status; request and response bodies are not persisted
by this handler. Status fields such as `ca_installed` are static metadata, not
a live certificate installation check; the bridge does not automatically attach to a running Burp/Caido instance.
See [proxy bridge](api-reference.md).

### Sub-Agent Delegation Fan-Out <a id="flow-delegation"></a>

```text
Parent Agent Task (Top-Level)
      |
      +---> handoff {"handoffs": [{"role": "api", ...}, {"role": "recon", ...}]}
              |
              +---> Child 1: api (own run, scoped to API skills)
              |       |---> Records findings -> Shares Knowledge Store
              |       +---> Emits brief summary -> Merged into Parent Observation
              |
              +---> Child 2: recon (own run, scoped to recon skills)
                      |---> Extracts endpoints -> Updates ASM Asset Tree
                      +---> Emits brief summary -> Merged into Parent Observation
```

---

## Ecosystem Organization & Modules <a id="build-ecosystems"></a>

| Ecosystem | Component | Path | Entry Point |
|---|---|---|---|
| **Go Module (CLI)** | `yummi` | `./` | `cmd/yummi/main.go` |
| **Go Module (Shared)** | `github.com/n0connect/yummi/shared` | `shared/` | library (`toolspec`, `secrets`, `ansi`, `capped`, `publicip`) |
| **Go Module (Orchestrator)** | `yummi-orchestrator` | `orchestrator/` | `cmd/orchestrator/main.go` |
| **Go Module (Sandbox MCP)** | `yummi-sandbox-mcp` | `sandbox-mcp/` | `main.go` |
| **Rust Crate** | `yummi-gateway` | `gateway/` | `src/main.rs` |
| **Node / React** | `ui` | `ui/` | `src/main.tsx` |
| **Python Package** | `yummi-brain` | `brain/` | `src/yummi_brain/main.py` |

---

## Non-Goals and Out-of-Scope Boundaries <a id="not-in-scope"></a>

- **Model Weight Bundling**: Yummi ships zero model weights. Local inference is provided by an external Ollama daemon; cloud inference uses external API endpoints.
- **Sandbox-Only MCP Client**: `internal/sandboxmcp` connects to the MCP server running inside the Kali sandbox container over `docker exec -i`. The legacy dormant host-spawning `internal/mcp` package has been removed.
- **Cross-Platform Host Network Control**: Gateway network enforcement is strictly Linux `nftables`-based. On macOS and Windows, gateway runs within a Linux VM provided by the container runtime.
