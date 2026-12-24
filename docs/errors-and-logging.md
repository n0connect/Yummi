# Errors and Logging

Every program has **one error module and one log module**. A failure path carries a
registered code; nothing outside the log module writes to a console or a log.

| Program | Error module | Log module | Codes |
|---|---|---|---|
| Orchestrator, Docker broker (Go) | `orchestrator/internal/apperr` | `orchestrator/internal/logging` | `OR-…` |
| Gateway (Rust) | `gateway/src/error.rs` | `gateway/src/logging.rs` | `GW-…` |
| Sandbox tool server (Go) | `sandbox-mcp/failure.go` | `sandbox-mcp/logging.go` | `SB-…` |
| CLI (Go) | `internal/apperr` | `internal/console` | `CLI-…` |
| UI (TypeScript) | `ui/src/shared/errors` | `ui/src/shared/logging` | `UI-…`, shows `OR-…` |
| Brain (Python, optional) | `brain/src/yummi_brain/errors.py` | `brain/src/yummi_brain/log.py` | `BR-…` |

## Rules

- A code's identifier is **never renamed or reused**: it stands in logs, API
  responses and support conversations.
- A code has a message for the operator: what happened and what to do next. The
  text of a system error (SQL, paths, answers of other servers) goes to the log and
  not to a client. The sandbox tools are the exception: their caller is the agent
  inside the sandbox, which needs a tool's own words to correct itself.
- Give a failure its code **where it starts**. The code closest to the origin wins
  (`apperr.CodeOf`), so wrapping with more context is always fine.
- `OR-GEN-001`, `SB-GEN-001`, `CLI-GEN-001`, `UI-GEN-001` and `BR-GEN-001` mean that
  an error reached a boundary without a code. That is a bug: register one.
- An error may be ignored only where a comment says why. For a side effect that must
  not stop the operation, log it: `logging.Failure`, `logging::if_failed`,
  `logger.tolerate`.
- The log module, not the caller, hides secrets, bounds long values and keeps a value
  from forging a line.

## Adding a code

1. Add it to the registry in the group it belongs to, with the next free number.
2. For an `OR-…` code, add the Turkish text to
   `ui/src/shared/errors/serverMessages.ts`. The English text comes with the response;
   `errors.test.ts` compares both lists.
3. Raise it: `apperr.New(code, "…")` for a failure of our own,
   `apperr.Wrap(code, err, "…")` for a system error.

A test in each program checks that identifiers are unique and messages complete.

## Where to look

- The LOGS tab shows the orchestrator's log, including lines the sandbox tool server
  sends (`sandbox tools: …`). Search for the code the UI shows.
- `docker compose logs gateway` has the technical detail behind a `GW-…` code.
- Log lines are JSON on stdout (the sandbox tool server uses stderr, because stdout
  carries MCP). Docker rotates them, see `logging` in `docker-compose.yml`.
