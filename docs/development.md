<- [Back to README](../README.md) · [Docs index](README.md)

# Development

This page assumes you've already completed [Installation](installation.md) - a working Go >= 1.27.5 toolchain with a C compiler, Rust/Cargo, and Node 22. It covers the fast, granular workflows for iterating on one piece of Yummi without rebuilding everything.

## Table of contents

- [Four Go modules — the mistake almost everyone makes once](#two-go-modules)
- [Fast rebuild after a source change](#rebase)
- [Fast feedback loops per component](#fast-loops)
- [Running a single test](#single-test)
- [Linting and vulnerability scanning](#lint-vuln)
- [Development bootstrap](#hot-reload)
- [The dev harnesses (`cmd/test_*`)](#dev-harnesses)
- [Agent quality gates](#quality-gates)
- [Complete suites and boundary verification](#boundary-verification)

---

## Four Go modules — the mistake almost everyone makes once <a id="two-go-modules"></a>

This is worth repeating from [Architecture](architecture.md#build-ecosystems) because it causes real confusion the first time: `go.mod` at the repo root, `orchestrator/go.mod`, `sandbox-mcp/go.mod` and `shared/go.mod` are **four independent Go modules**. Running `go test ./...` from the repo root only ever exercises the CLI module — every orchestrator and sandbox-mcp test is silently skipped, not failed, so there's no error to tip you off.

> [!IMPORTANT]
> **Mandatory sandbox execution placement**: Never run `go test` directly inside `sandbox-mcp` on the developer host machine. Live sandbox-MCP tests launch real tools, tmux sessions, and headless Chromium, which require Linux Docker, UID 1000, and the container runtime. Always use `make _test-sandbox-mcp` to build `sandbox-mcp/Dockerfile.test` and run real tests inside an isolated Kali container.

```bash
# WRONG — silently skips every orchestrator_test.go and sandbox-mcp test
go test ./...

# RIGHT
go test ./...                     # CLI (root module)
(cd shared && go test ./...)       # What orchestrator and sandbox-mcp share
(cd orchestrator && go test ./...) # Orchestrator unit tests
make _test-sandbox-mcp            # Sandbox-MCP tests (inside isolated Kali container)
```

`make test` (and its granular pieces below) already get this right — it's specifically ad-hoc `go test`/`go build`/`go vet` invocations outside the Makefile where this bites people.

---

## Fast rebuild after a source change <a id="rebase"></a>

```bash
make rebase
```

The habitual `make stop && make close && make clean && make build && make start` wastes real time: `make build` compiles native binaries to `./bin` and `ui/dist` that the Docker images never consume at all, and neither `clean` nor `close` touch Docker's own build cache, images, or volumes. `make rebase` checks dependencies and ensures the model backend, then runs `build`, `down`, `up` (a failed build leaves the running stack alone) — Docker's own layer cache does the real work (the `go mod download`/`npm install` layers are skipped when `go.sum`/`package-lock.json` haven't changed), so unchanged dependency layers can be reused. It retains Docker cache/images/volumes and may start Ollama or pull the selected model. For source edits without taking the stack down first, use `make start BUILD=1`; ordinary `make start` skips builds when all five local images exist. `make clean` removes native outputs, repository `*.db` files, and brain virtualenv/checkpoints; it does not clear Docker caches or volumes.

The sandbox tool set (the Kali packages) is kept as its own image, `localhost/yummi/sandbox-base:local`. `make rebase` and `make start BUILD=1` rebuild it only when its part of `sandbox/Dockerfile` changes, so a source change never downloads the tools again. `make sandbox-base REFRESH=1` updates the tools to the newest Kali; `make sandbox-base ADOPT=1` takes them from an existing `yummi/sandbox:local` image in seconds.

---

## Fast feedback loops per component <a id="fast-loops"></a>

```bash
make _build-cli           # just ./bin/yummi
make _build-orchestrator  # just ./bin/yummi-orchestrator (needs cgo — see Installation)
make _build-gateway       # just gateway/target/release/yummi-gateway
make _build-ui            # just ui/dist via vite build
```

```bash
make dev-orchestrator      # local Go API; does not start supporting containers
make dev-ui                # cd ui && npm run dev — Vite HMR dev server on :3000
```

`dev-orchestrator` is useful for API and prompt iteration, but it does not start a sandbox or set an Ollama URL. Export `YUMMI_OLLAMA_URL=http://127.0.0.1:11434` when model calls are needed. Any code path that executes a pentest command still needs the supporting sandbox/gateway/proxy stack.

`dev-ui`'s Vite server proxies `/api` and `/ws` to `http://127.0.0.1:9080` (`ui/vite.config.ts`), so pairing it with `dev-orchestrator` running on that port gives you HMR on the frontend against a real, fast-iterating backend — no Docker rebuild for either side while you're touching UI + API code together.

---

## Running a single test <a id="single-test"></a>

```bash
# orchestrator module — must cd or prefix, it's a separate go.mod (see above)
(cd orchestrator && go test ./internal/agent/eino -run '^TestRun')
(cd orchestrator && go test ./internal/conductor -run '^TestValidatorApprovalRequired$')
(cd orchestrator && go test -race ./...)

# root module
go test ./internal/cli -run '^TestParseTopLevelOptionsDefaultUI$'

# gateway (Rust) — substring filter matches the checked-in test
(cd gateway && cargo test test_allow_in_scope)

# sandbox-mcp module — executes inside isolated Kali container
make _test-sandbox-mcp
```

Use real components and in-memory SQLite where appropriate. New tests must not introduce mock components, fake providers, injected resolvers, or replacement transports. Existing unit suites also contain scripted/local-server fixtures; their presence is not permission to add new replacements for the real execution boundary. `ui/src/test/setup.ts` only supplies missing jsdom browser APIs (`scrollIntoView`, `ResizeObserver`). Use `-race` for concurrency-sensitive Go packages such as `agent`, `agent/eino`, `gate`, and `execution`.

`make test-agent-live` runs the real-model/real-sandbox test with `LIVE_TEST_MODEL` (default `qwen3:8b`). Start the stack first: a missing sandbox container **skips** the test, which still exits 0, so read the output; a missing Ollama or model fails it:

```bash
make test-agent-live
```

The `cmd/test_engine` and `cmd/test_loop` binaries under `orchestrator/cmd/` are dev harnesses in the same spirit — they drive the real conductor and its execution loop against a real backend for manual exploration, not automated mocks.

---

## Linting and vulnerability scanning <a id="lint-vuln"></a>

```bash
make lint    # scripts/lint.sh — golangci-lint for each Go module: root, shared, orchestrator, sandbox-mcp
make vuln    # govulncheck — supply-chain scan, all four Go modules
```

`golangci-lint` works on one Go module at a time, so `scripts/lint.sh` runs it at the repo root (CLI module), in `shared/`, `orchestrator/` and `sandbox-mcp/`. CI runs the same script. Each module is checked twice, against two configurations at the repo root:

| Configuration | Applies to | Rules |
| --- | --- | --- |
| `.golangci.yml` | the whole tree | errors, `go vet`, `staticcheck`, unused code, `gofmt` |
| `.golangci.new-code.yml` | code changed since the revision it names, without tests | short functions (`funlen`, `gocognit`), no copies (`dupl`), no unused parameters or results, rows and response bodies closed, errors compared with `errors.Is` |

The second one needs the git history: in a shallow clone, run `git fetch --unshallow` first.

---

## Development bootstrap <a id="hot-reload"></a>

```bash
make dev
```

Runs `scripts/dev.sh`: the installer, followed by `docker compose up -d sandbox`. Both scripts hardcode Docker, so they do not honor `CONTAINER_ENGINE=podman` or Make's insecure-bridge overlay. It does not run a watcher, Vite, the orchestrator, gateway, or broker. Prefer the full stack plus `make dev-ui` or explicitly configured `make dev-orchestrator` for development requiring those services. The Compose UI already occupies port 3000 (and proxies port 9080); stop the conflicting service before binding a host dev server to either port.

---

## The dev harnesses (`cmd/test_*`) <a id="dev-harnesses"></a>

`orchestrator/cmd/test_engine`, `cmd/test_loop` and `cmd/test_openai_backend` are small, runnable Go programs (not `_test.go` files — genuine `main` packages) for driving specific layers interactively against real dependencies while developing:

```bash
cd orchestrator
go run ./cmd/test_engine          # exercise the conductor engine directly
go run ./cmd/test_loop            # conductor plus sandbox execution feedback loop
go run ./cmd/test_openai_backend  # scripted multi-part-goal scenarios against the agent + a real OpenAI-compatible model
```

`test_openai_backend` takes `EINO_STEP_BUDGET` and `SCENARIO_ID` env filters to reproduce one scenario in isolation, and reuses `eino.NewOpenAIChatClient` — the same client the orchestrator itself uses when `YUMMI_EINO_MODEL_BASE_URL` points the agent at a non-Ollama server.

All three compile to `orchestrator/test_engine`, `orchestrator/test_loop`, `orchestrator/test_openai_backend` if built in place — already covered by `.gitignore`, so building one locally won't accidentally get committed.

## Agent quality gates <a id="quality-gates"></a>

`make _test-orchestrator` includes one model-independent quality contract: `TestPersonaGoldenFixtures` reads every checked-in `persona/v0.1/golden_tests/*.yaml`. How good the work of an agent is gets judged only with a real model: the live suite checks what the server recorded (completion, successful and repeated commands, required command families, verified findings), loads the same skill registry and runs as the same UID `1000:1000` as the production sandbox bridge. The criteria and scenarios are in [Agent Quality & Evaluation](agent/quality-and-evaluation.md):

```bash
make test-agent-eval LIVE_TEST_MODEL=qwen3:14b
```

To reproduce one failing scenario while iterating, set `YUMMI_EVAL_CASE` to its ID, for example `E5-largest`.

A task that does not end, too little successful work, a repeated command or a missed criterion fails the test after the transcript is printed. `.github/workflows/weekly-agent-eval.yml` runs the suite every Sunday with `qwen3:4b`.

## Complete suites and boundary verification <a id="boundary-verification"></a>

`make test` includes root Go, shared Go, orchestrator Go, gateway Rust, UI Vitest, Docker-contained sandbox-MCP, optional brain tests, and archived QC evidence checks. Brain tests skip when uv is absent; when installed they run `uv sync`, `ruff check`, and `pytest`. The QC suite needs Python 3. `make test` is not a live-model or packet-boundary proof.

When changing REST request/response types in `orchestrator/internal/api`, regenerate the OpenAPI 3.1 contract and typed UI definitions with `make _gen-openapi` (runs `orchestrator/cmd/openapi-gen` → `ui/openapi.json` → `npm run gen:api` → `ui/src/entities/api.generated.ts`).

```bash
make test
make test-security-boundaries
```

The second target runs three checks, each with its own target. They build images and create disposable containers, and never touch the running Compose stack:

| Target | What it proves | What it needs |
|---|---|---|
| `make test-gateway-kernel` | Real routed IPv4/IPv6 nftables and conntrack: lockdown, revocation, TTL expiry | A privileged container without network, for `ip netns` mounts |
| `make test-research-integration` | Installed sandbox MCP → policy API → gateway → approval and retry | The `yummi/sandbox:local` image; no network, no Docker socket |
| `make test-control-boundary` | Who can reach the operator API, the broker and the UI | The local Docker Unix socket and free `172.21/22/23.0.0/24` networks; it refuses to run when they overlap with existing ones |

The research check has no network, so a transport failure after the approval is the expected end. It does not prove a real external fetch.

Sandbox-MCP builds and tests belong in Docker. Use `make _test-sandbox-mcp` (networkless test container, no host mounts) or `make docker-build` for runtime images. The current aggregate `make build` also invokes a host `_build-sandbox-mcp`, which conflicts with that placement rule; use the individual CLI/orchestrator/gateway/UI native targets above instead.

`make lint` covers Go only. CI additionally runs gateway Clippy and `cargo audit`, the UI lint, dead-code and build checks, the brain's tests, ShellCheck and Hadolint, and builds every image; `.github/workflows/ci.yml` is the actual matrix. See [UI and CI checks](ui/ci-verification.md).
