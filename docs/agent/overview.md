[Back to Project README](../../README.md) · [Docs index](../README.md)

# Agent overview

Yummi translates goals into plans and sandbox tool calls. The model proposes actions; the orchestrator records execution, the operator controls approvals, and the gateway controls forwarded network traffic. A completed task or a fluent summary alone does not establish that the goal was achieved.

## Engine and execution

One engine runs agentic tasks: `orchestrator/internal/agent/eino`, built on CloudWeGo's Eino ADK with native tool calling. It implements `agent.TaskRunner`, the interface the API depends on. Specialists run on the same engine and have no specialists of their own, which limits delegation to one level. See [the task loop](task-loop.md).

The optional [Python brain](../../brain/README.md) is a separate LangGraph client of the operator REST API, not a second engine of the orchestrator. Its operator API authority and lifecycle differ from task execution.

Local inference uses Ollama. An explicitly configured OpenAI-compatible base URL (`YUMMI_EINO_MODEL_BASE_URL`) serves the conductor as well as the agent, despite the `EINO` prefix. Provider selection alone does not supply an endpoint or credentials. See [configuration reference](../configuration.md).

The tier registry defaults to `gpt-oss:20b` for `standard` and `gpt-oss:120b` for `expert`; an explicit model overrides the preset. These are configuration defaults, not guarantees about model competence. Historical lab observations in `conductor/tier.go` do not establish a universal parameter-count floor or current provider recommendation.

The model acts through native tools including `run_command`, `handoff`, `remember`, `skill_view`, `update_plan`, `report_progress`, `ask_operator`, `finish`, `search_pentest_tools`, `run_pentest_tool`, and directly wrapped sandbox MCP tools (core scanners, persistent tmux terminals, Chromium automation, and web research). Sandbox tool schemas come from MCP discovery; use the installed server's `tools/list`, rather than a fixed count in documentation.

Shell and MCP calls of a task enqueue into `execution.Store`. The executor either runs a scoped shell through `sandbox.Bridge` or dispatches to the installed sandbox MCP server through a persistent Docker exec transport. Both run as UID/GID `1000:1000`. Agent code does not spawn host processes. The separate operator `/sandbox/exec` endpoint reuses the scoped shell path directly; it is not an agent task or an execution-store enqueue.

## Independent approvals

Command approval and network permission are independent:

- In `ask_permission`, commands of a task require approval. A per-task `auto-approve` override skips only non-high-severity commands without a forced approval reason.
- In `ask_permission`, structural destructive floors (`ForceApprovalReason`) always wait. In `auto`, nothing does: commands, flagged output, new destinations, questions and step budgets are settled without the operator.
- Outside `auto`, threat output has its own hold with `pending_approval_kind=threat`; approving a command does not authorize its output.
- Gateway `block_all`, `block_all_except_rules`, `allow_all` and `ask_every_time` determine egress. An execution may wait separately in `awaiting_egress_approval`; in `auto` it is approved at once. Gateway restart resets the mode to `block_all`.

Automated approval clients must verify task/session/proposal identity and exact `pending_mcp_tool`/`pending_mcp_args`; display command text is not executable authority.

## Operator events and evidence

The initial chat POST starts a task and returns its identity; it does not wait for the final report. The UI follows `task.status`, `execution.status` and `agent.activity` envelopes on `/ws/events` and loads persisted state/history. Envelope `event` identifies lifecycle subtypes such as `execution.running` and `execution.completed`.

Shell executions support incremental `execution.output` chunks as well as running heartbeats. Output chunks are live-only; lifecycle replay is bounded and scoped by a process epoch and monotonically increasing sequence. Clients must resync from REST after an epoch change or replay gap. MCP calls generally return their completed result rather than shell output chunks.

Finding verdicts check whether quoted evidence is traceable to successful tool output. The labels of verified findings are heuristics, not independent proof of exploitation. See [quality and evaluation](quality-and-evaluation.md) and [execution provenance](execution-provenance.md).

![Completed Task Summary card in the Agent tab showing the end of the summary and the findings, each marked verified or candidate by the server](../assets/screenshots/readme/hero-agent-tab.png)

## References

| Area | Reference |
|---|---|
| Loop, approvals, evidence, limits and recovery | [The task loop](task-loop.md) |
| Notes, tactics and asset records | [Memory & Knowledge](memory-and-knowledge.md) |
| Playbook selection and delegation | [Skills & Sub-agents](skills-and-subagents.md) |
| Chromium sessions and networking | [Browser automation](browser-automation.md) |
| Public search/fetch and evidence limits | [Web research](web-research.md) |
| Docker execution and MCP discovery | [Sandbox execution](sandbox-execution.md) |
| Runtime placement | [Sandbox confinement](sandbox-confinement.md) |
| Dated verification evidence | [QC history](web-research-qc.md) · [17 October deployment snapshot](live-deployment-2026-10-17.md) |

Source: `orchestrator/internal/agent/task_runner.go`, `eino/run.go`, `eino/pipeline.go`, `orchestrator/cmd/orchestrator/{agent,models}.go`, `internal/api/event_hub.go` and `handlers_system.go`.
