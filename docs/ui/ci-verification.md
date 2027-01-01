# CI execution placement

UI validation in GitHub Actions runs ESLint (`npm run lint`), dead-code/unused-export
checking (`npm run knip`), Vitest (`npm test`), and the production build
(`npm run build`). The Docker `quality` target (`ui/Dockerfile`) runs `npm run lint`,
`npm run knip`, and Vitest (`npm test -- --run`) for full local/CI parity.

The Go CI jobs `go-root` and `go-orchestrator` run `go test -race ./...`; the second one
covers the `shared` module too. The
weekly live agent eval workflow (`.github/workflows/weekly-agent-eval.yml`) brings up
`yummi-ui` alongside `orchestrator`, `gateway`, `sandbox`, and `docker-proxy` so host
port `:9080` is published for the eval runner. It runs every Sunday and on demand, never on a push.

Sandbox-MCP tests launch real commands and Chromium. GitHub Actions first builds
the real Kali sandbox image, then runs `make _test-sandbox-mcp`. Tests execute as
UID 1000, without networking, host mounts or capabilities, with a read-only root
filesystem and narrowly scoped temporary filesystems. Runtime confinement remains
enabled; tests must not bypass it or be moved onto the CI runner directly.

The first CI sandbox build can take substantially longer than subsequent runs;
BuildKit's GitHub Actions cache preserves build layers, not runtime permissions.
Provider-backed research and autonomous-model QC require a separately configured,
gateway-routed live sandbox; the isolated CI suite does not claim to cover them.
