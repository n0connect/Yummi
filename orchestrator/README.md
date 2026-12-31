# orchestrator — the Go Brain & API

> For the full, kept-current reference, see [docs/modules/orchestrator.md](../docs/modules/orchestrator.md) and [docs/agent/](../docs/agent/).

The orchestrator owns everything AI/API/execution-related: the LLM **conductor**, the **agent engine**, the **knowledge store** (world model, ASM matrix, learning loop), the **reporting engine**, and the REST + WebSocket API. It bridges commands to the Kali sandbox **only** through the gateway trust boundary — it never touches nftables directly and never shells out to the host on behalf of the model.

> Separate Go module: `github.com/n0connect/yummi/orchestrator`. Tests under `internal/*` must run from this directory (or with the `orchestrator/` prefix) — a different module than the repo-root CLI.

---

## Quick Start

```bash
cd orchestrator && go run ./cmd/orchestrator      # local (gateway socket + sandbox, or degraded mode)
# or, from repo root:
make _build-orchestrator && ./bin/yummi-orchestrator
```

Native default listen: `127.0.0.1:9080`. Compose binds the main API to
`0.0.0.0:9080` inside the container and publishes no orchestrator port.
`OperatorAccess` checks the actual socket peer: only loopback and the exact
UI control address `172.21.0.4/32` are operator peers in Compose; spoofed
forwarded headers confer no authority. Host loopback ports `3000` and `9080`
both terminate at UI nginx, which proxies API/WebSocket traffic over the
internal control network.

The orchestrator joins private `172.20.0.0/24` at `.3`, internal control
`172.21.0.0/24` at `.3`, and external egress. Sandbox policy reads use the
separate `172.20.0.3:9081` listener: hostname policy and literal-IP egress
checks only, with no mutation/approval/session routes. The constrained Docker
broker is control-only at `172.21.0.5`; the UI is `.4`. Only the UI joins the
normal `172.22.0.0/24` ingress bridge. Isolated OrbStack requests through the
published ports appeared to nginx as exactly `172.22.0.1`, not an arbitrary
trusted subnet. See [network topology](../docs/architecture.md#network-topology).

---

## Package Layout

```text
cmd/
  orchestrator/          Binary entrypoint (main, services, models, agent, server)
  docker-proxy/          Constrained Docker exec broker (sandbox UID/GID 1000 only)
  openapi-gen/           Generates ui/openapi.json from Huma OpenAPI 3.1 registrations
internal/
  agent/                 What a task is: TaskRunner interface, store, gate, evidence
    store.go, task.go      SQLite task store + pub/sub; Task struct & status
    gate.go, held_run.go   Operator wait gate & durable restart holds (held_runs)
    findings.go            Evidence rule: verdict of every claimed finding
    delegation.go          Bookkeeping of specialist runs
    activity.go            Typed TRACE ActivityEvents
    eino/                  The agent engine (Eino ADK, native tool calling)
      run.go                 One run: attempts, finish audit, recovery
      pipeline.go            Validate, gate, execute, threat scan, verdict
      hold.go, overflow.go   Durable approval interrupts & proactive summarization
      loop_guard.go          Refuses repetition
      handoff_tool.go        Delegate one or more subtasks concurrently (depth-1)
  knowledge/             World model (LEAF pkg) — single owner of all structured knowledge
    store.go               targets, findings, procedural_memory, persistent_context, assets, scope_rules
    assets.go              Hierarchical Attack Surface Management (ASM) tree matrix
    program_scope.go       Bug-bounty in-scope/out-of-scope program rules & live classifier
    procedural.go          target-scrubbed tactic recording (the learning loop)
    retrieval.go           RetrievalStrategy — structured SQL recall (excludes current-task cmds)
    semantic_retrieval.go  Local Ollama embeddings with structured fallback
  report/                Multi-format Pentest & Bug Bounty Report Generator (H1, VRT, Exec, JSON, program-scope warnings)
  skill/                 Declarative SKILL.md registry; threat-scanned on load
  skillcurator/          Autonomous skill creation from successful trajectories (SQLite quarantine store)
  security/              Content-layer fail-closed
    threatscan/            injection/exfil/C2/invisible-unicode scan + ANSI stripping
    invariants/            architectural fitness tests (exec-path, no-agent-exec, no-raw-chat, no-telemetry)
  conductor/             AI engine
    engine.go, tools.go    LLM inference, native tool calling, persona, per-session chat history
    validator.go           RISK CLASSIFICATION ONLY (no scope decisions, no tool allowlist)
    destructive.go         mvdan.cc/sh/v3 bash AST destructive-command floor
    approval.go            In-memory proposal store with TTL
    tier.go, persona.go    Ollama tier presets (standard / expert), persona YAML loader
    golden.go, policy.go   Deterministic persona boundary fixtures and policy
  scope/                 Single source of truth for ExtractTargets(command) (leaf)
  execution/ executor/   Execution lifecycle store (rationale-aware) and processor (scope check -> sandbox)
  llm/                   Ollama client, Resilient breaker, unified eino-ext OpenAI client, provider/context-window resolvers
  sandbox/ gateway/      Docker exec bridge, IPC client to the gateway daemon
  sandboxmcp/            Persistent Docker MCP client; shares toolspec with sandbox-mcp via ../shared
  database/              Shared SQLite opener, pre-migration backups, embedded numbered Goose migrations
  controlaccess/         Exact socket-peer CIDR, Host, and Origin authorization guard
  dockerproxy/           Constrained Docker exec broker implementation
  apperr/ logging/       Registered OR-* error codes and structured redacting log sink
  pubsub/ modeltext/     Generic in-process pub/sub hub and model output normalization
  retention/             Background retention cleaner for aged session data
  session/ health/       SQLite session CRUD, ring-buffer health metrics
  api/                   REST routes, Huma OpenAPI 3.1 (openapi.go), unified decisions (decisions.go), domain handlers, WS events/desktop
  config/                Typed environment config loader (caarlos0/env/v11)
```

---

## Key Data Flows

### Chat -> Agentic Task:

```text
UI -> POST /api/v1/chat -> conductor (detects start_task)
   -> eino.Runner.CreateAndPlan() -> Start()
   -> loop until finish or ask_operator:
        model turn -> tool call -> validate -> approval -> executor (scope check) -> threat scan -> observation
   -> task.status events over /ws/events; summary persisted in session chat
```

See [the task loop](../docs/agent/task-loop.md).

### Chat -> Single Command:
`conductor.ChatWithHistory()` returns `suggest_command` proposals -> `POST /api/v1/decisions/prop_<id>` (with required `session_id`; emits `decision.changed`, coded `OR-DEC-*` errors) -> `execution.Store.Enqueue()` -> `executor` (`scope.ExtractTargets` -> hostname policy + DNS -> gateway egress verdict for every address of every target -> `sandbox.Bridge.Exec`) -> `execution.status` events. All operator gates (proposals, task commands, threat holds, egress holds, questions, and step budgets) are listed via `GET /api/v1/sessions/{sessionID}/decisions` and resolved via `POST /api/v1/decisions/{id}`. In `auto` approval mode none of them waits for the operator.

---

## Configuration

| Variable | Default | Purpose |
|---|---|---|
| `YUMMI_ORCHESTRATOR_HOST` / `_PORT` | `127.0.0.1` / `9080` | Listen address / port |
| `YUMMI_DB_PATH` | `~/.yummi/sessions.db` | SQLite database |
| `YUMMI_OLLAMA_URL` | _(empty)_ | Ollama endpoint; empty + no compatible endpoint override = conductor declines |
| `YUMMI_OLLAMA_MODEL` | `gpt-oss:20b` | Explicit model tag; takes precedence over a tier |
| `YUMMI_DATA_RETENTION_DAYS` | `0` | Auto-pruning retention horizon for historical executions |

See the [configuration reference](../docs/configuration.md) for model routing, native versus Compose defaults, settings not forwarded into containers and generated-skill storage.
