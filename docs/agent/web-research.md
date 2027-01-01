# Browser and web research

Sandbox-only search and fetch, a browser HTTP/CONNECT/WebSocket proxy, bounded evidence and independent command, egress and threat approvals. What was checked live, and its limits, stands in the dated records: [QC of October 2026](web-research-qc.md) and the [17 October deployment](live-deployment-2026-10-17.md).

Research executes in `sandbox-mcp` as UID 1000. Neither the host nor the
orchestrator performs research HTTP or DNS. All external connections traverse
the existing gateway. The fixed internal orchestrator policy endpoint is read
only; sandbox tools cannot edit gateway rules. Existing gateway hostname and
packet policy apply; the tools never open egress automatically.

Research DNS and the agent Chromium profile use Cloudflare DNS-over-HTTPS at
`1.1.1.1:443`, entirely inside the sandbox. This is the implemented resolver path; historical port-53 availability observations are not a guarantee about every deployment. Rules-only deployments must
permit that resolver IP as well as approved destinations; no host DNS fallback
or policy bypass is used. Chromium preferences are documented by the
[Chromium resolver preference definitions](https://chromium.googlesource.com/chromium/src/+/5977f0b3b658787f95f42d1390d3f6129b0f12c9/chrome/common/pref_names.h).

## Setup & Operator Control

Web research is disabled by default. Operators can toggle it at runtime:
- **Interactive UI Toggle**: Click the globe button (`btn-web-search`) directly in the chat composer bar. When active, it highlights in accent teal (`aria-pressed="true"`). If disabled or write fails, it rolls back gracefully and research tools immediately fail closed.
- **REST API Control**: `GET /api/v1/system/web-search` and `POST /api/v1/system/web-search` (`{"enabled": true|false}`) read and update an orchestrator-owned atomic toggle exposed to `sandbox-mcp` via the read-only policy endpoint (`GET http://172.20.0.3:9081/v1/web-search-policy`). Sandbox commands can no longer tamper with the toggle state via `/tmp` files.
- **Environment Configuration**: `YUMMI_WEB_SEARCH_MODEL` (an OpenRouter model) and
`YUMMI_WEB_SEARCH_API_KEY` (its credential) configure the provider in the sandbox service. `YUMMI_WEB_SEARCH_ENABLED=true` has no effect in the Compose stack: Compose passes it to the sandbox only, and there the orchestrator's answer wins, which starts as disabled. Turn research on with the toggle or the REST call after every orchestrator start; the variable counts only when the orchestrator itself gets it (native development) or when its policy endpoint cannot be reached. `web_fetch` needs the enabled state but does not require a search-provider model/key. Credentials are never arguments, output, or provider error bodies. `sandbox-mcp` captures `YUMMI_WEB_SEARCH_API_KEY` at startup and unsets it from its process environment; `sandbox/entrypoint.sh` unsets it before starting `supervisord` and `sandbox.Bridge.Exec` invokes shell commands via `env -u YUMMI_WEB_SEARCH_API_KEY` so ordinary sandbox commands and desktop terminals do not inherit the key. Enabling research is separate from granting egress and does not configure a provider key/model by itself.

Search sends the public query to OpenRouter/Exa and incurs provider charges.
Only send public information; do not include private engagement data.
The operator must permit the provider and desired source destinations through
gateway policy. In `block_all`, denied connections fail. In `ask_every_time`, sandbox policy checks can return a typed `egress_approval_required` request with pinned IPs; `executor.processMCP` maps this to `awaiting_egress_approval`. Operator approval, given without a click in `auto` approval mode, adds the exact rule and requeues the execution. In rules-only mode destinations need matching permission. None of these paths lets the sandbox change gateway rules. Research supports public HTTPS,
port 443, and rejects private/link-local/loopback/reserved DNS destinations.

## Agent tools

- `web_search`: `query` (3–1000 bytes), `max_results` (1–10), `include_domains`,
  `exclude_domains`, and `depth` (`standard` or `deep`). Returns provider
  excerpts with actual citation URLs. No usable citations is an error.
- `web_fetch`: `url`, `offset`, `max_chars` (256–12000), `find`. Fetches original
  HTML/plain text, converts HTML to Markdown via `html-to-markdown/v2`
  (preserving headings, tables, lists, and code blocks while stripping executable
  markup), and returns a source digest and text window with `next_offset`.
  Bodies are bounded at 1 MiB; redirects at three.
- `browser_session`: `status` reports actual mode and isolated session labels;
  `reset` closes every browser session before changing modes.
- Existing browser tools cover navigation, accessible snapshots and refs,
  keyboard/mouse actions, JavaScript, screenshots, cookies/storage and tabs.
  `browser_open(session=...)` selects an isolated cookie/storage context. Tabs
  are context-scoped. `headless=false` uses the sandbox desktop only.

Research results carry `UNTRUSTED_WEB_CONTENT`, URL, title, retrieval timestamp,
SHA-256 and unclassified trust. The UI displays clickable source cards with
escaped excerpts. Provider snippets and hashes are not independent verification
of claims, and web research does not prove the assessment target vulnerable.

## Limits

HTTPS research does not execute JavaScript or accept arbitrary headers/cookies;
use authorized browser tools for those pages. CAPTCHA/login may require the
operator. PDF parsing is not implemented in the plain-text fetch tool. Website
availability, provider quotas and access controls remain external constraints;
the agent must report them truthfully. Content heuristics and the existing
orchestrator threat scan reduce injection risk but are not a complete defense.
Browser navigation is serialized in the active session; concurrently steering
the same browser from independent agent tasks is not an isolated workflow.
The persistent MCP transport survives completion/cancellation of individual
tool-call contexts; orchestrator shutdown explicitly closes it. Normal research
JSON windows are retained up to 16 KiB in model observations, rather than being
cut into invalid head/tail fragments. Larger reports remain bounded valid JSON
with an explicit `EXCERPT_TRUNCATED` notice; fetch smaller windows or use `find`.
Model summaries can still be wrong despite correct source text. Operators must
check consequential claims against the displayed originals; live QC checks
actual source/argument/browser artifacts rather than trusting task status.

## Validation

`sandbox-mcp/Dockerfile.test` runs real Chromium and real tools in a networkless
Kali test container, including cookie/storage isolation, context-scoped tabs,
viewport screenshot dimensions and state-file confinement. Live QC additionally
requires the running stack, a configured provider and a real model.
Provider-backed claims require separate real provider calls.

Primary integration references: [OpenRouter web search annotations and filters](https://openrouter.ai/docs/guides/features/plugins/web-search),
[Rod browser contexts](https://pkg.go.dev/github.com/go-rod/rod#Browser.Incognito),
[html-to-markdown/v2](https://pkg.go.dev/github.com/JohannesKaufmann/html-to-markdown/v2) and
[Go HTML tokenizer](https://pkg.go.dev/golang.org/x/net/html).
