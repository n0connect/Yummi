[Back to Project README](../../README.md) · [Docs index](../README.md) · [Agent overview](overview.md)

# The task loop

An agentic task is a loop of model turns and tool calls. `orchestrator/internal/agent/eino` runs it on [CloudWeGo's Eino ADK](https://github.com/cloudwego/eino): Eino drives the conversation, and Yummi decides what a tool call may do, when a finish counts and what is evidence.

## One run <a id="one-run"></a>

`Runner.Start` claims the task (a second start is refused), and `run.go` drives it until it is completed, paused, stopped or failed.

1. `goalParts` splits a goal that asks for several things. The step budget grows with the parts: `max(configured, min(80, 6 + 12 * parts))`.
2. `taskBrief` puts memory, the compact `SKILLS` index, up to three matching playbooks, and the open parts in front of the opening message. `instruction` holds the persona and the rules that never change. Standing operator guidance (mid-task chat messages and non-trivial paused-task answers) is persisted in `Checkpoint.Guidance`, re-injected into every new attempt/compaction/resume, and inherited by spawned specialist tasks.
3. The model answers with tool calls (`run_command`, MCP tools, `read_output`, `map_record`, `map_query`, `memory_search`, `update_plan`, `report_progress`, `handoff`, `remember`, `skill_view`, etc.), which run one after another. One answer of the model is one step.
4. `finish` and `ask_operator` end the conversation. `ask_operator` pauses the task with the question; in `auto` a top-level task does not have the tool and is told to decide itself. Each model turn also accumulates provider-reported token usage into `Task.TokensUsed`.

Transient HTTP errors from upstream model endpoints (`429`, `502`, `503`, `504`, connection resets) are retried with bounded backoff by `resilientChatModel` without retrying garbled tool calls, context overflows, or timeouts.

Tool outputs truncated in model observations remain stored in full inside `runTrace`, and the model can inspect arbitrary byte ranges or keyword matches on demand via `read_output(index, query, offset, limit)`.

## From a tool call to the sandbox <a id="pipeline"></a>

`pipeline.go` is the only way there, for `run_command` and for every sandbox tool:

```text
validate -> repetition check -> approval -> execution.Store -> threat scan -> verdict -> observation
```

- **Approval.** The operator reads every text argument of a tool call, with hidden characters written out, because the arguments run as they are. `ask_permission` gates every command, except that a task with the per-task override skips the gate below high severity. A `ForceApprovalReason`, the structural destructive floor, gates there in any case. `auto` gates nothing and logs a destructive command that runs. The approved arguments are the ones that run. Gateway egress approval is separate and belongs to the execution store; in `auto` the API layer gives it at once, for single addresses only and never for a network range, for at most 32 holds per execution, and not again for a target that stayed closed.
- **Threat hold.** Output that trips the threat patterns waits for the operator. In `auto` it goes on to the model with the scanner's warning in front. The operator can accept or discard it in the UI; the REST decision API (`POST /api/v1/decisions/taskout_*` with `choice: "approve"` and a non-empty `reason`) also supports replacing held output with redacted text.
- **A command that takes too long** is canceled and costs one step. Canceling ends the `docker exec` client; a process in the sandbox that ignores its closed output can outlive it.

## Loop guard <a id="stuck-detection"></a>

`loop_guard.go` keeps the last six commands together with their output signatures. It is outcome-aware: interactive workflows such as `browser_snapshot` after `browser_interact`, sequential `term_run`/`term_read` calls, or distinct URL probes are permitted when state/output progresses, while exact zero-progress repeats, alternating pairs, flag-thrashing on the same tool, and five identical attempts against the same route of a host are refused. A refusal tells the model why and is no evidence of anything.

## Finishing <a id="premature-finish"></a>

A finish without any tool call (when an executor is wired) is rejected on both single-part and multi-part goals and sent back without trusting model-only prose. For multi-part goals, the planning model names any parts that recorded work does not cover and continues the task (at most three times). Operator guidance that arrived too late to be read also earns one more turn. After that the finish stands, so `completed` alone does not prove that every part was done.

Model plan updates go through `Store.ReplaceModelPlan`; execution status, results and counters belong to the server. See [execution provenance](execution-provenance.md).

## Findings and evidence <a id="finding-verification"></a>

The model may claim a finding with a quote. `agent.JudgeFindings` looks for the quote against the full (untruncated) tool outputs recorded in the run; case, quotation marks and whitespace differences are normalized.

| Verdict | Meaning |
|---|---|
| `verified` | The quote stands in the output of a command that succeeded. |
| `unverified` (`candidate`) | Nothing was quoted, the quote is too short, or it was not found. |
| `operator` | Recorded manually by the operator rather than inferred by the agent. |
| `unsupported` | The quote stands only in the output of commands that failed (not persisted as an active finding). |

A verified finding also carries an `oracle_kind` (`tool_evidence`, `response_diff`, `dom_execution`, `oob_interaction`, etc.) derived from the actual supporting tool command and output (not from claim title keywords). Both `verdict` and `oracle_kind` are persisted on `knowledge.Finding`, deduplicated per `(session_id, title)`, displayed in the TRACE UI, and surfaced in exported Markdown reports.

## Limits and recovery <a id="recovery"></a>

| Situation | What happens |
|---|---|
| Step budget used up | The budget counts for the whole task, over retries and resumes. The task pauses. The operator grants up to 30 steps per answer, 120 in all, or stops it. In `auto` a top-level task takes 30 more by itself each time and is stopped at 120; a specialist returns to its parent as before. |
| Context window pressure / full | When `ModelNumCtx > 0`, proactive Eino summarization middleware compacts the conversation at 80% (`4/5`) of the window (once >= 7 messages exist), falling back to a bounded work log if summarization fails. If the model server still returns an overflow error, reactive compaction retries at most twice before failing with `OR-AGT-019`. |
| Garbled tool call from the model server | One new attempt with the recorded work. |
| Call of a tool that does not exist | The model is told how to find the right one. |
| Operator does not answer an approval | The task pauses after `ApprovalTimeout` (20 minutes) and can be resumed. |
| Restart of the orchestrator | Top-level approval holds (command or threat) checkpoint via `tool.StatefulInterrupt` in SQLite `held_runs`, so the exact held call can be answered and resumed after restart. Other interrupted calls are resumed from recorded activity without replaying the in-flight call; specialists are stopped and reconciled by their parent. |

`Gate.Wait` is the only place that waits for an interactive operator verdict (after durable checkpointing for top-level holds). `ActiveRuns` holds the running loop of each task, so a stop reaches the loop and the command it waits for.

Source: `run.go`, `pipeline.go`, `hold.go`, `goal.go`, `brief.go`, `tools.go`, `loop_guard.go`, `finish.go`, `continuation.go`, `budget.go`, `overflow.go` and `resume.go` under `orchestrator/internal/agent/eino`; `findings.go`, `gate.go`, `held_run.go`, `active_runs.go` and `store.go` under `orchestrator/internal/agent`.
