[Back to Project README](../../README.md) · [Docs index](../README.md) · [Agent overview](overview.md)

# The task loop

An agentic task is a loop of model turns and tool calls. `orchestrator/internal/agent/eino` runs it on [CloudWeGo's Eino ADK](https://github.com/cloudwego/eino): Eino drives the conversation, and Yummi decides what a tool call may do, when a finish counts and what is evidence.

## One run <a id="one-run"></a>

`Runner.Start` claims the task (a second start is refused), and `run.go` drives it until it is completed, paused, stopped or failed.

1. `goalParts` splits a goal that asks for several things. The step budget grows with the parts: `max(configured, min(80, 6 + 12 * parts))`.
2. `taskBrief` puts memory, the matching playbooks and the open parts in front of the opening message. `instruction` holds the persona and the rules that never change.
3. The model answers with tool calls, which run one after another. One answer of the model is one step.
4. `finish` and `ask_operator` end the conversation. `ask_operator` pauses the task with the question.

## From a tool call to the sandbox <a id="pipeline"></a>

`pipeline.go` is the only way there, for `run_command` and for every sandbox tool:

```text
validate -> repetition check -> approval -> execution.Store -> threat scan -> verdict -> observation
```

- **Approval.** The operator reads every text argument of a tool call, with hidden characters written out, because the arguments run as they are. `ask_permission` gates every command, except that a task with the per-task override skips the gate below high severity. `auto` gates only commands with a `ForceApprovalReason`, the structural destructive floor. The approved arguments are the ones that run. Gateway egress approval is separate and belongs to the execution store.
- **Threat hold.** Output that trips the threat patterns waits for the operator in every mode. They can accept it, replace it with redacted text, or discard it.
- **A command that takes too long** is canceled and costs one step. Canceling ends the `docker exec` client; a process in the sandbox that ignores its closed output can outlive it.

## Loop guard <a id="stuck-detection"></a>

`loop_guard.go` keeps the last six commands. It refuses an exact repeat, two commands that alternate, one tool with trivially different flags, and five attempts at the same route of a host. A refusal tells the model why and is no evidence of anything.

## Finishing <a id="premature-finish"></a>

A finish of a goal with several parts is audited: the planning model names the parts that the recorded work does not cover, and the task goes on with them, at most three times. A finish without any tool call is sent back without asking the model. Operator guidance that arrived too late to be read also earns one more turn. After that the finish stands, so `completed` alone does not prove that every part was done.

Model plan updates go through `Store.ReplaceModelPlan`; execution status, results and counters belong to the server. See [execution provenance](execution-provenance.md).

## Findings and evidence <a id="finding-verification"></a>

The model may claim a finding with a quote. `agent.JudgeFindings` looks for the quote in what the tools of the run returned; case, quotation marks and the width of gaps do not matter.

| Verdict | Meaning |
|---|---|
| `verified` | The quote stands in the output of a command that succeeded. |
| `candidate` | Nothing was quoted, the quote is too short, or it was not found. |
| `unsupported` | The quote stands only in the output of commands that failed. |

A verified finding also gets a label such as `tool_evidence`, `dom_execution` or `oob_interaction`. The label is a guess from words and patterns. It does not mean that Yummi reproduced the exploit, ran a browser or received a callback.

## Limits and recovery <a id="recovery"></a>

| Situation | What happens |
|---|---|
| Step budget used up | The budget counts for the whole task, over retries and resumes. The task pauses. The operator grants up to 30 steps per answer, 120 in all, or stops it. |
| Context window full | The work so far is compacted and the run goes on, at most twice. Then it fails with `OR-AGT-019`. |
| Garbled tool call from the model server | One new attempt with the recorded work. |
| Call of a tool that does not exist | The model is told how to find the right one. |
| Operator does not answer an approval | The task pauses after `ApprovalTimeout` (20 minutes) and can be resumed. |
| Restart of the orchestrator | Running tasks are resumed from the recorded activity. The interrupted call is not replayed. |

`Gate.Wait` is the only place that waits for the operator. `ActiveRuns` holds the running loop of each task, so a stop reaches the loop and the command it waits for.

Source: `run.go`, `pipeline.go`, `loop_guard.go`, `finish.go`, `continuation.go`, `budget.go`, `overflow.go` and `resume.go` under `orchestrator/internal/agent/eino`; `findings.go`, `gate.go`, `active_runs.go` and `store.go` under `orchestrator/internal/agent`.
