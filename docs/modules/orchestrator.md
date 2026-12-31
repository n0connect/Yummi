[Back to Project README](../../README.md) · [Docs index](../README.md)

# Module: orchestrator (Go)

This page maps `orchestrator/` packages by **architectural boundary** — what each component owns, and what it deliberately does not touch.

`orchestrator/go.mod` (`github.com/n0connect/yummi/orchestrator`) is an independent Go module, isolated from root CLI and `sandbox-mcp` (sharing contracts with `sandbox-mcp` via the `shared/` module `github.com/n0connect/yummi/shared`).

---

## Table of Contents

- [Entry Point](#entry-point)
- [Package Map](#package-map)
- [Lower-Level Shared Packages](#leaf-packages)
- [The Conductor / Executor Boundary Rule](#where-things-plug-in)

---

## Entry Point <a id="entry-point"></a>

`cmd/orchestrator` wires the packages together: `services.go` (storage,
gateway, sandbox), `models.go` (which model serves what), `agent.go` (the
agent engine) and `server.go` (the operator router and the separate read-only
sandbox policy listener). Compose publishes neither listener directly: host
loopback ports 3000/9080 go through UI nginx on the UI-only ingress bridge.
The main API uses exact socket-peer authorization on internal control;
`172.20.0.3:9081` exposes policy checks without operator routes. See
[network topology](../architecture.md#network-topology). Dependencies are
instantiated explicitly without reflection or magic containers.

---

## Package Map <a id="package-map"></a>

| Package | Responsibility | Deliberately Excluded Concerns |
|---|---|---|
| **`internal/agent`** | The `TaskRunner` interface the API depends on, the task store, approval gate (`gate.go`), evidence rule (`findings.go`), delegation bookkeeping (`delegation.go`) and notes. | The loop itself, and command execution mechanics (`exec.go` strictly enqueues). |
| **`internal/agent/eino`** | The agent engine on CloudWeGo Eino ADK with native tool calling: the task loop (`run.go`), the tool pipeline (`pipeline.go`) and the tools. Discovers sandbox MCP tools (typed/cataloged wrappers, recon utilities, tmux terminals, browser automation, and research). | Process execution mechanics (uses orchestrator executor). |
| **`internal/api`** | REST routes (`routes.go`), Huma OpenAPI 3.1 contract (`openapi.go`), unified operator decisions (`decisions.go`), WebSocket event hub (`event_hub.go`), desktop WS bridge (`desktop.go`), and SSE logs. Domain handlers (`handlers_session.go`, `handlers_chat.go`, `handlers_execution.go`, `handlers_assets.go`, `handlers_report.go`, `handlers_proxy.go`, `handlers_gateway.go`, `handlers_skills.go`, `handlers_trace.go`, `handlers_system.go`, `handlers_scope.go`, `tasks.go`, `agent_terminals.go`). | LLM internals and packet-policy enforcement. |
| **`internal/apperr`**, **`internal/logging`** | The error module (registered codes) and the log module (the only sink, redaction, LOGS buffer). See [Errors and Logging](../errors-and-logging.md). | Decisions about what to do on a failure. |
| **`internal/config`** | Typed environment loader using `caarlos0/env/v11`. | Runtime service wiring (`cmd/orchestrator`). |
| **`internal/database`** | Shared SQLite opener (WAL, busy timeout), pre-migration `VACUUM INTO` backups, and numbered embedded Goose migrations (`migrations/`). | Domain queries (owned by individual stores). |
| **`internal/controlaccess`** | Exact socket-peer CIDR, local `Host`, and `Origin` guard for the operator API. | Route handlers and firewall rules. |
| **`internal/dockerproxy`** | Constrained Docker exec broker (`cmd/docker-proxy`) restricting requests to the configured sandbox container, UID/GID `1000:1000`, and broker-issued exec IDs. | General Docker lifecycle operations. |
| **`internal/conductor`** | AI conductor engine (`engine.go`), native Eino tool calling (`tools.go`), risk classification floor (`validator.go`, `mvdan.cc/sh/v3`-based `destructive.go`, `safe_pipeline.go`), TTL proposal store (`approval.go`), model tiers (`tier.go`), and persona fixtures (`golden.go`). | Network firewall rules and command execution. |
| **`internal/knowledge`** | World model: targets, security findings, procedural tactics, persistent context, Attack Surface Management (`assets.go`), and program scope rules (`program_scope.go`). | Firewall manipulation and execution dispatch. |
| **`internal/report`** | Multi-Format Reporting Engine: compiles session data into HackerOne Markdown, Bugcrowd VRT Markdown, Executive Management summaries, and JSON with program-scope classification/warnings. | Session persistence and network execution. |
| **`internal/skill`** | Declarative `SKILL.md` offensive playbooks; content threat-scanned on load. | Direct binary execution. |
| **`internal/skillcurator`** | Autonomous skill creation: sanitizes successful trajectories (`sanitize.go`) and quarantines drafts in SQLite for operator review. | Live activation without operator consent. |
| **`internal/security/threatscan`** | Content-layer prompt-injection, exfiltration, C2, and unicode scanner. | Network rules and process spawning. |
| **`internal/security/invariants`** | AST-walking fitness function tests locking execution invariants in CI. | Production runtime operations. |
| **`internal/shellcmd`** | Reads a shell line without quotes and escapes, together with the commands it hands to a further shell. Shared by `scope` and the destructive floor. | Running anything, and what exists only at run time (variables, command output, script files, encoded payloads). |
| **`internal/scope`** | Single source of truth for `ExtractTargets(command)` across IPs, CIDRs, and URLs. | Reachability verdicts (sole authority is gateway). |
| **`internal/execution`** | Execution lifecycle store: state transitions (`queued` -> `running` -> `completed` / `failed`), bounded result capture and optional live output chunks, rationale tracking (`execution.ContextWithRationale`), and heartbeat ticks. | Policy decisions. |
| **`internal/executor`** | `RunScopedCommand` and `processMCP`: single execution path that queries gateway scope over IPC before invoking sandbox bridges. | Chat, proposals, and persona prompt logic. |
| **`internal/sandboxmcp`** | Orchestrator client and catalog for sandbox-resident MCP, browser, research, and terminal session tools over persistent `docker exec -i`. | Direct shell pipelines. |
| **`internal/sandbox`** | `bridge.go`: executes commands as the non-root user (`UID 1000:1000`; selected tool file capabilities remain effective) inside the Kali container with timeout and buffer caps. | Scope decisions and risk classification. |
| **`internal/gateway`** | Length-prefixed Unix IPC socket client connecting to the Rust gateway daemon. | Scope evaluation rationale. |
| **`internal/session`** | SQLite CRUD persistence for sessions, chat turns, and audit trails. | Execution mechanics. |
| **`internal/retention`** | Background pruning of aged session/execution history (`YUMMI_DATA_RETENTION_DAYS`). | Active task execution. |
| **`internal/pubsub`**, **`internal/modeltext`** | Generic in-process pub/sub hub and model output text/thinking-tag normalization helpers. | Transport and persistence. |
| **`internal/health`** | Ring-buffer telemetry metrics (memory, latency, goroutines) and health probes. | Business logic. |
| **`internal/llm`** | Ollama chat/embedding client (`client.go`, `embed.go`), resilient circuit breaker (`resilient.go`), unified `eino-ext` OpenAI chat model (`openai_client.go`), provider detection (`provider.go`), and context-window resolution (`context_window.go`). | Persona formatting. |
| **`internal/dnsresolve`** | Leaf resolver querying Cloudflare DNS (`1.1.1.1`) directly. | Network policy decisions. |

---

## Lower-Level Shared Packages <a id="leaf-packages"></a>

`internal/scope`, `internal/knowledge`, and `internal/security/threatscan` are leaf packages. They avoid dependencies on agent/conductor/executor, preventing cyclic dependencies and keeping core data models isolated. “Leaf” here describes that layering, not a claim of zero dependencies on lower-level helpers or libraries.

---

## The Conductor / Executor Boundary Rule <a id="where-things-plug-in"></a>

The boundary between `conductor` and `executor` is an inviolable architectural invariant:
- **`conductor`** understands AI reasoning, intent detection, proposals, and risk classification. It **never** executes commands or inspects network routes.
- **`executor`** understands network scope, gateway IPC, firewall rules, and container execution. It **never** parses prompts or manages chat history.

## Model endpoints and privacy

Local Ollama is the default. An explicit `YUMMI_EINO_MODEL_BASE_URL` selects a compatible endpoint for conductor/chat and the agent. It supports configured provider selection (`ollama`, `openrouter`, `openai`); a compatible endpoint can also be another local server. Remote endpoints receive the prompt/context sent to them. The optional embedding path remains separately configured through Ollama. Research HTTP/DNS/provider credentials and parsing stay inside sandbox-MCP; the orchestrator does not implement a host web-search client.
