# ui — Frontend

> Quick local overview. For the full, kept-current reference (directory structure, why `features/` and `pages/` are split, state management), see [docs/modules/ui.md](../docs/modules/ui.md); for what each tab does, see [docs/usage-guide.md](../docs/usage-guide.md).

React 18 + Vite single-page application. Served by nginx on port 3000 in Docker; proxies `/api/` and `/ws/` to orchestrator at port 9080.

## Stack

- **React 18** + **TypeScript** (with OpenAPI-generated types via `openapi-typescript`)
- **Vite** (build) + **Vitest** (tests) + **ESLint** + **knip**
- **react-router-dom v7** for client-side routing
- **@tanstack/react-query** for server-state caching and **partysocket** for resilient WebSocket streaming
- **xterm.js** for the watch-only view of the agent's terminals
- **Design system**: Graphite & Phosphor — Geist/Geist Mono fonts, phosphor-teal accent (`#2dd4bf`), CSS custom properties (`light-dark(...)`)

## Directory layout

```
src/
  app/            Global providers, router, App.tsx, app.css (design tokens)
  entities/       Shared TypeScript types (types.ts + api.generated.ts from ui/openapi.json via `npm run gen:api`)
  features/       Self-contained feature modules
    assistant/    Chat panel — auto-expanding multiline input with file drag-and-drop, web-search toggle button (`btn-web-search`), message rendering with command rationales, TaskSummaryMessage completion cards (flags, copy, CVE badges), cited ResearchSources cards, proposal bar
    chat/         Chat/event stream hook (useChatStream — partysocket WS, jittered backoff)
    decisions/    Unified operator decision hooks and DecisionCard (command, output_release, egress, question, step_budget)
    desktop/      Desktop panel — on-demand click-to-activate noVNC/websockify canvas & status (saves RAM/VRAM)
    operator/     Operator status dot
    tasks/        Agent task tracker (live plan steps, progress, TaskSummary styling)
    trace/        TRACE tab panels:
                  - AssetTreePanel: Attack Surface Management (ASM) hierarchical tree
                  - ScopeRulesPanel: Program-scope rules (include/exclude) & live classifier
                  - FindingsPanel: Severity-aware, filterable findings matrix with PoCs
                  - ProxyBridgePanel: HTTP proxy traffic stream injection
                  - ReportExportModal: Multi-format report export (HackerOne, Bugcrowd, Exec, JSON)
    gateway/      GATEWAY tab — status, rules, 4-way egress mode, tamper-evident audit log
    debuglog/     SSE log stream panel
    health/       Health page widgets & telemetry
    sessions/     Session rail and session mutations
    skills/       Pending-skill review hooks
    statusbar/    Top nav: [AGENT] [TERMINALS] [TRACE] | [DESKTOP] [LOGS] [GATEWAY] [HEALTH], status dot, Light/Dark theme toggle
    system/       System status cards
  pages/          Route-level page wrappers
    chat/ agent-terminals/ trace/ desktop/ logs/ gateway/ health/   one page per tab (/, /agent-terminals, /trace, /desktop, …)
  shared/
    api/          fetchJSON wrapper (http.ts), TanStack Query client (queryClient.ts), WebSocket helpers (runtime.ts)
    components/   Generic UI primitives (YummiLogo, DropOverlay, LogLine)
    errors/       Coded server error message catalog (serverMessages.ts)
    logging/      Structured logger with credential redaction synced with shared/secrets
    i18n/         Build-time string translation table (strings.ts, driven by YUMMI_LANG)
    lib/          Sanitization, presentation helpers, and useTheme.ts (Light/Dark themes)
  test/setup.ts   jsdom stubs for scrollIntoView and ResizeObserver
```

> `test/setup.ts` only supplies two browser APIs missing from jsdom. Individual tests may script network/browser boundaries, while component and hook logic remains the code under test.

## Development

```bash
# Local dev server (HMR on :3000, proxies to orchestrator on :9080)
make dev-ui
# or directly:
cd ui && npm run dev

# Build for production
make _build-ui

# Tests
make _test-ui
# or:
cd ui && npm test
```

## Adding a new feature

1. Create `src/features/<name>/` with a component, optional CSS, and optional hooks
2. Wire it into a page under `src/pages/`, or add a route/nav entry in `app/App.tsx` and `features/statusbar/StatusBar.tsx`
3. Use the semantic CSS custom properties from `app/app.css` for theming

## Design tokens (app.css) & Theme Engine

The UI supports both Dark and Light themes with automatic system preference detection and a manual toggle in the navigation bar.

| Token | Dark Value | Light Value | Use |
|---|---|---|---|
| `--bg-base` | `#0a0c0e` | `#eef0f2` | App background |
| `--bg-primary` / `--bg-secondary` | `#0e1113` / `#14181b` | `#f7f8f9` / `#ffffff` | Panel canvases and surfaces |
| `--border` | `rgba(255,255,255,0.08)` | `rgba(16, 20, 26, 0.10)` | Borders |
| `--accent` | `#2dd4bf` | `#0f766e` | Phosphor teal — primary interactive |
| `--text-primary` | `#f4f7f6` | `#10141a` | Primary text |
| `--text-secondary` / `--text-muted` | translucent | translucent | Secondary and muted text |
| `--green` / `--yellow` / `--orange` / `--red` | semantic palette | semantic palette | State, risk, and error colors |

## API contract

The UI communicates with orchestrator via:

| Endpoint | Method | Purpose |
|---|---|---|
| `/api/v1/chat` | POST | Send chat message, start agentic task |
| `/api/v1/sessions/{sessionID}/decisions` | GET | List pending operator decisions (`command`, `output_release`, `egress`, `question`, `step_budget`) |
| `/api/v1/decisions/{id}` | POST | Resolve a pending operator decision (`session_id` required; `OR-DEC-001`..`OR-DEC-005` on error) |
| `/api/v1/tasks/{id}` | GET | Poll task state |
| `/api/v1/tasks/{id}/auto-approve` | POST | Set per-task auto-approval toggle |
| `/api/v1/agent-terminals` | GET | List active persistent background tmux sessions |
| `/api/v1/agent-terminals/{id}` | GET | Fetch terminal state and recent screen/scrollback lines |
| `/api/v1/sessions/{sessionID}/assets` | GET | Retrieve ASM asset hierarchy (`format=tree` or `format=flat`) |
| `/api/v1/sessions/{sessionID}/scope-rules` | GET/POST | List/add program-scope rules |
| `/api/v1/sessions/{sessionID}/scope-rules/{ruleID}` | DELETE | Remove one program-scope rule |
| `/api/v1/sessions/{sessionID}/scope-rules/classify` | POST | Live hostname classification against program scope |
| `/api/v1/sessions/{sessionID}/report` | GET | Generate exportable reports (HackerOne, Bugcrowd, Executive, JSON) |
| `/api/v1/proxy/inject` | POST | Inject HTTP request/response flows into knowledge graph |
| `/ws/events` | WS | Event envelopes with bounded lifecycle replay (`execution.status`, `task.status`, `decision.changed`, etc.); chat/output chunks are live-only |
| `/ws/desktop` | WS | noVNC / websockify stream (Desktop tab) |
| `/api/v1/system/web-search` | GET/POST | Query or toggle operator web-search capability |
| `/api/v1/system/logs` | SSE | Structured log stream (Logs tab) |

## State management

- **@tanstack/react-query** (`QueryClientProvider` in `App.tsx`) for server-state caching, polling, and mutations
- **partysocket** (`features/chat/useChatStream.ts`) for `/ws/events` subscriptions and cache invalidation
- **Local React state** (`useState`) for component-local UI concerns — no Redux/Zustand global store

Current JSON shapes and event envelopes are documented in the [API reference](../docs/api-reference.md). Desktop activation connects the viewer; it does not start/stop the container XFCE/VNC processes.
