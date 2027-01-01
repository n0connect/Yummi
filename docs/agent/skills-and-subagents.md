[Back to Project README](../../README.md) · [Docs index](../README.md) · [Agent overview](overview.md)

# Skills and sub-agents

Skills provide declarative methodology; specialist roles provide bounded task delegation. Neither creates a new execution authority. Commands from the main agent and specialists use the same sandbox execution and gateway policies.

## Skill artifacts <a id="skills"></a>

Built-in playbooks live in `persona/v0.1/skills/<name>/SKILL.md`, the Agent Skills format. Operator-approved generated playbooks use the same layout under `YUMMI_AUTO_SKILL_DIR` (default `$YUMMI_HOME/skills`) and merge into the registry at startup. Use `GET /api/v1/skills` for the actually loaded names, versions and provenance rather than a fixed source-file count.

`SKILL.md` is YAML frontmatter followed by the knowledge text:

```markdown
---
name: example-probe
description: One line, at most 1024 characters.
metadata:
    version: 1.0.0
    triggers: probe, banner grab
    tools: nmap
---
The method the model follows.

## Sources

- https://example.org/reference
```

`name` must equal the directory name. `metadata` maps strings to strings: `triggers` (required) and `tools` are comma separated, or one per line when an item holds a comma; `version` defaults to `1.0.0`; `origin` and `source` record provenance. A trailing `## Sources` bullet list is read as references and is not shown to the model. The registry computes a content digest, validates shape/limits and strict-scans name/description/knowledge before loading. Invalid skills are skipped with an error code in the log. `tools` recommends tools; it is not an executable allowlist or a grant of permission.

Earlier releases stored approved skills as `<name>.yaml` in the auto-skill directory. They are converted at startup, and the old file is kept as `<name>.yaml.migrated`. Pending drafts in the old form stay readable.

## Selection and progressive loading <a id="skill-selection"></a>

`Registry.Select(goal, tools, max)` scores case-insensitive **whole-word** trigger matches (`containsWholeWord`, bounded by non-letter/non-digit Unicode runes) using IDF-weighted trigger specificity plus an exact skill-name match bonus against the goal and tool names, then sorts by score descending and name ascending. A non-positive `max` defaults to three. This deterministic suggestion algorithm does not prove a playbook applies.

The opening task brief (user message) carries both the up-to-three goal-matched playbooks and the compact `SKILLS` index (up to five suggested playbooks with one-line descriptions plus remaining names within the 3,500-byte index budget).

The `skill_view` tool loads a full playbook by exact name. Its use produces an `ActSkill` trace activity. Unknown names return a recoverable tool failure. `Registry.Subset` limits a specialist's available playbooks to its configured skills; unknown subset names are ignored.

The source directory includes web/API, authentication, AD, cloud, network, binary, hardware/RF and adversary-emulation methodology. A playbook describing a technique does not establish that required software, hardware or network access exists in the running sandbox.

## Specialist roles <a id="subagents"></a>

Role YAML lives in `persona/v0.1/subagents/` and is loaded by `LoadSubAgentDefs`. Each definition supplies identity/principles/planning, skill names and a `route`: at most 80 characters that say when to pick the role, the only text about it in the `handoff` tool. A role with a route that is too long, or with a skill name that does not exist, is left out and its error code is logged; the other roles load. Specialists share the stores, the approval gate and the execution path of the top-level runner. `GET /api/v1/agent/roles` describes the loaded roster. Use exact registered role names instead of relying on a static count.

Example arguments of the `handoff` tool:

```json
{"handoffs":[
  {"role":"api","goal":"Inspect the authorized API schema for access-control test cases",
   "known":"/openapi.json is public; /admin answers 403","expected":"Endpoints that take an object id"},
  {"role":"recon","goal":"Identify endpoints in the authorized application's JavaScript"}
]}
```

`role` and `goal` are required; `known` (what is established or ruled out), `expected` (what to return), and `resume_task_id` (to continue an earlier specialist run) are optional. The specialist's opening message carries these fields; `known` and `expected` are bounded, cleaned, threat-scanned and framed as leads, not instructions.

Every handoff answers with `task_id`, `status` (`completed`, `budget_exhausted`, `timed_out`, `failed` or `refused`), `summary`, `findings`, `commands tried`, and `open points`.

A specialist that ran out of steps, asked a question or waited in vain for an approval is closed when it returns, and its `open points` say that it can be resumed. `resume_task_id` then continues it under the same task with its earlier commands in the brief, a fresh share of steps, and the operator guidance that its parent has received since. Only the task that delegated it can resume it, only in the same role, and only once per pause. A specialist that the operator stopped, that timed out, failed or completed stays closed; such a `resume_task_id` is answered with `refused` and starts nothing.

Each specialist role also carries scoped tool groups (`AllowedToolGroups`) so specialists only see the tool families relevant to their role, and defaults to a 15-step budget (`subAgentSteps = 15`, aligned with the parent's default budget). Notes and findings recorded by specialists are stamped with provenance `origin = "subagent"`. Delegated work creates child tasks with parent identity and separate step budgets; command approvals remain visible to the operator.

## Bounds and lifecycle <a id="concurrent-handoff"></a>

The coordinator runs at most three specialists at once. One coordinator is shared across tasks of the top-level runner; this is not a system-wide quota covering independent orchestrators or the Python brain. The configured parent deadline bounds a fan-out, including time queued for a slot.

The coordinator records run/task identity, role, goal (`subgoal` in the API), outcome and timing, retains bounded recent history and supports individual interruption. Operators can list delegations and interrupt a run through `/api/v1/agent/delegations` and `/api/v1/agent/delegations/{id}/interrupt`.

Specialists are constructed with an empty `SubAgents` map, bounding built-in delegation to depth one. This prevents recursive handoff through that runner configuration; it does not remove the cost of each allowed child run.

Handoff results are stripped of ANSI codes and get a threat banner when the specialist's text or command output is suspicious. What a specialist's commands printed counts as evidence for the parent's findings; its summary does not. That annotation is not the same as the separate blocking threat approval hold (`pending_approval_kind: "threat"`) applied to tool output. Findings and persistent notes retain their own knowledge-store validation policies.

## Generated playbooks <a id="auto-skill"></a>

![Trace tab: pending skill drafts with Approve and Reject, and the rejected drafts kept as an audit trail](../assets/screenshots/agent/pending-skill-approval.png)

A successful top-level trajectory can be submitted to the bounded background `skillcurator.Worker` (specialist subtasks do not independently trigger curation). Before calling the drafting model, the curator sanitizes target/IPv6/hostname/credential material and skips empty trajectories or goal+tool trajectories already covered by a live registry skill. Drafted candidates are schema-validated, strict threat-scanned, deduplicated against pending drafts, and placed in the quarantined pending-skill store; they never auto-activate.

`POST /api/v1/skills/pending/{id}/approve` claims the pending record, writes and syncs a temporary `SKILL.md`, renames it into its directory under the configured auto-skill directory, upserts the live registry and commits promotion. A failed promotion must not be described as approved. Operators can inspect/reject pending proposals through the skill API. The optional brain can submit a trajectory to `/skills/propose` but cannot promote it through its own MCP tool set.

Source: `orchestrator/internal/skill/skill.go`, `internal/agent/delegation.go`, `internal/agent/eino/skill_tool.go`, `internal/agent/eino/handoff_tool.go`, `internal/skillcurator/`, `internal/api/routes.go` and `orchestrator/cmd/orchestrator/agent.go`.
