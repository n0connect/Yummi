[Back to Project README](../../README.md) · [Docs index](../README.md) · [Agent overview](overview.md)

# Sandbox execution confinement

Sandbox tools launch real programs: Chromium, tmux, nmap and the rest. This page says where they may run, how that is enforced and how their tests keep to it. What was checked live, and when, stands in the dated records listed in the [docs index](../README.md).

## The guard

`requireSandboxRuntime` (`sandbox-mcp/confinement.go`) runs before the MCP server starts and again before browser discovery, profile access, CDP probing, tool subprocess capture and every tmux call. It requires all of these:

- Linux, and UID 1000;
- the Docker marker `/.dockerenv`;
- the installed binary `/usr/local/bin/yummi-sandbox-mcp`, a regular file that neither group nor others can write.

No environment variable overrides it. Browser discovery looks at `/usr/bin/chromium` only, never at a browser of the developer.

The guard prevents execution in the wrong place by accident. It is not cryptographic attestation and does not hold against a malicious container administrator. The gateway remains the authority over the network.

## Tests

`make _test-sandbox-mcp` is the only supported way to run the tests of `sandbox-mcp`; never run `go test` there on the host. It needs a local `yummi/sandbox:local` image and builds `sandbox-mcp/Dockerfile.test`:

1. A Go builder container compiles the test binary and proves that the guard rejects a start outside the sandbox.
2. The binary is copied into the real Kali image.
3. The tests run as UID 1000 with `--network none`, all capabilities dropped, a read-only root filesystem, temporary `/tmp` and `/home/pentester`, no host mounts and no Docker socket.

Chromium (headless), tmux and the tools are real; no fake browser, provider, resolver or transport is added. The test image takes nmap's file capabilities away and puts `/usr/lib/nmap` first on `PATH`, so that it scans unprivileged under `--cap-drop ALL`. The normal sandbox image is not affected, and a running sandbox is neither changed nor restarted.

The separate build target `boundary-audit` runs the architecture invariants of the orchestrator (`internal/security/invariants`) without network.

## Lifetime of the MCP process

The orchestrator reaches the server through one persistent `docker exec -i --user 1000:1000`. This process outlives single calls, because browser pages, element references and terminals live in it; `Client.Close` ends it when the orchestrator shuts down.

## Web research

`web_search` and `web_fetch` follow the same rule: their HTTP and DNS-over-HTTPS clients run only inside the sandbox. Their content heuristics are weaker than `threatscan.ScopeStrict` and no complete protection against injection. See [Web research](web-research.md).
