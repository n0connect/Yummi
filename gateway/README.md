# gateway — Trust Boundary

> For the full, kept-current reference, see [docs/modules/gateway.md](../docs/modules/gateway.md) and [docs/security-model.md](../docs/security-model.md).

gateway is the Rust daemon that installs and manages the `nftables` policy between the Kali execution container (sandbox) and external networks. Agent/direct-exec traffic is opened through its IPC API; an operator can also select blanket `allow` mode or add manual rules.

---

## Design Principle

**Fail-closed by default.** On startup, gateway installs its `nftables` rules before spawning the IPC server. A normal daemon crash does not run cleanup, so those rules remain in the gateway container's network namespace.

```text
gateway starts -> commit block_all rules -> open IPC
operator selects mode / rules -> commit kernel update -> publish policy
crash or shutdown -> retain last committed rules while namespace survives
restart -> reinstall block_all before IPC
```

A daemon crash is not automatic revocation of already-open destinations or an
active `allow_all` mode. Timed kernel elements still expire; static/blanket allows
can persist. Administrative `--cleanup` explicitly removes enforcement. A periodic
reconciler repairs kernel state and attempts lockdown on repair failures; failure
to commit lockdown is reported as inconsistent enforcement.

The always-blocked floor (`is_always_blocked`) comes before every egress mode. It covers IPv4/IPv6 loopback, link-local (including the cloud-metadata address `169.254.169.254`), multicast and unspecified addresses, CGNAT (`100.64.0.0/10`) and IPv4-mapped IPv6 (`::ffff:0:0/96`). The kernel carries the same classes as its first destination rules (`ALWAYS_BLOCKED_V4`/`_V6` in `network/ruleset.rs`), except the unspecified addresses, which are not routable. RFC1918 private ranges are not part of this floor; configured block rules control them.

---

## Package Layout

```text
src/
  main.rs       Entry point: CLI flags, config load, tokio runtime
  lib.rs        Public re-exports
  clock.rs      Time helpers
  config.rs     YAML config loader (scope, policy, watchdog params)
  error.rs      Registered gateway error codes (GW-*)
  logging.rs    Structured log sink
  watchdog.rs   RSS memory ceiling + heartbeat writer
  policy/
    mod.rs      PolicyEngine — RwLock-protected allow/block state with TTL expiry
    rules.rs    IP/CIDR rule types, egress modes, and rule-source tags
    hostname.rs Runtime hostname allow/block glob policy
  ipc/
    mod.rs      Unix domain socket server (tokio), connection semaphore
    handlers.rs IPC request dispatch and SO_PEERCRED authorization
    protocol.rs Length-prefixed JSON request/response framing
  network/
    mod.rs      Traffic metadata types
    ruleset.rs  Renders complete nftables rulesets from EnforcementPlan
    mac.rs      MAC address randomization
    nftables.rs Linux/nftables controller — FORWARD chain, egress modes, fingerprint masking
  observer/
    mod.rs      Best-effort /proc/net diagnostic observer for the gateway namespace
  audit/
    mod.rs      SQLite WAL audit log with SHA-256 hash chain
    schema.sql  Audit database schema
config/
  default.yaml  Default scope and policy configuration
```

---

## IPC Protocol

The orchestrator communicates with gateway over a Unix domain socket (`/run/yummi/gateway.sock`) using a length-prefixed JSON request/response protocol:

```text
[ 4-byte big-endian length ][ JSON request body ]
[ 4-byte big-endian length ][ JSON response body ]
```

### Request Types (`src/ipc/protocol.rs`):

| Method | Purpose |
|---|---|
| `check_scope` | Check an IP target (or apply mode-only semantics to an unresolved name; an optional `purpose` records an allowed check in the audit chain) and return a verdict (`allow` / `block` / `needs_approval`). |
| `check_hostname` | Name-level verdict (`allow` / `block` / `neutral`) against configured hostname patterns. |
| `get_hostname_policy` | Configured plus runtime hostname allow/block patterns. |
| `add_hostname_rule` / `remove_hostname_rule` | Edit hostname patterns in memory; resets on restart. |
| `get_status` | Security level, rules-active status, uptime. |
| `ping` | Liveness heartbeat. |
| `add_temporary_rule` | Open a destination an operator approved for a held execution (`{network, ttl_secs, description?}`). |
| `add_manual_rule` | Add an operator-sourced TTL allow rule (`{network, ttl_secs, reason}`). |
| `remove_rule` | Drop a rule by ID. |
| `list_rules` | Active rules (tagged by `source: config|agent|manual`). |
| `set_egress_mode` / `get_egress_mode` | Read/write the runtime 4-way egress switch (`block_all`, `block_all_except_rules`, `allow_all`, `ask_every_time`). |
| `get_audit_log` | Recent tamper-evident audit entries. |
| `get_fingerprint_config` | Current fingerprint-masking config. |

---

## Egress Modes

The gateway enforces a 4-way master switch over the `nftables` FORWARD chain:
- **`block_all`** (`block`): Default state. Drops gateway-forwarded sandbox egress, including DNS and packets on established connections, ignoring active allow rules.
- **`block_all_except_rules`** (`block_except_rules`, `rules_only`): Default-drop, but permits destinations explicitly matched by active temporary allow rules or configured CIDRs.
- **`allow_all`** (`allow`): Blanket allows remaining routed sandbox traffic after configured packet blocks.
- **`ask_every_time`** (`ask`): Prompts the operator for interactive authorization on each new destination IP/hostname.

Egress mode resets to **`block_all`** on every gateway daemon restart (fail-closed by design).
UDP/53 to the resolvers in `network.dns_resolvers` is an explicit exception in the three other modes, after
configured destination blocks. Every forwarded sandbox-sourced packet rechecks
current scope. In rules-only/ask mode, approval expiry/removal blocks established
flows that depended on that approval and have no other matching allow; `allow_all`
does not require temporary approvals. Local and same-subnet traffic, including
read-only policy requests, does not traverse this FORWARD chain. Other containers'
traffic and return traffic keep their source-based pass-through.

### Real kernel regression

The ignored Rust integration test uses the production controller and real Linux
nftables/conntrack with three routed network namespaces (sandbox, destination,
and unrelated container), once for IPv4 and once for IPv6:

```sh
docker build -f gateway/Dockerfile.kernel-test -t yummi/gateway-kernel-test:local .
docker run --rm --pull never --network none --privileged yummi/gateway-kernel-test:local
```

The disposable container needs privilege for network namespace mounts. It has no
host mounts, Docker socket, published ports or external network. Never run this
test binary on a live gateway. Checks include log-burst exhaustion, DNS lockdown,
established TCP revocation, explicit deny precedence, unrelated source traffic,
approval survival across mode changes, and kernel TTL expiry/removal of live flows.
Regular `cargo test` does not run the privileged test.

---

## Policy Engine

Rules with a TTL expire automatically. Configured blocks beat allows, with one exception: a manual allow overrides a configured block when its prefix is at least as specific. Agent-created rules cannot do so. Policy and kernel agree on this order; in the forward chain the first match wins:

1. address-class floor: drop
2. manual rules (`@manual_targets`), except in `block_all`: accept
3. configured `scope.block`: drop
4. configured and temporary allows (`@allowed_targets`), in the restricted modes: accept
5. DNS to the configured resolvers, except in `block_all`: accept
6. everything else of the sandbox: accept in `allow_all`, otherwise log and drop

In `allow_all` the API verdict skips the configured blocks while the kernel still applies them, so an `allow` there does not promise that a packet arrives.

Network scope is configured in the gateway's own YAML config (`config/default.yaml`) — the gateway is the sole scope authority:

```yaml
scope:
  allow:
    - "192.168.1.0/24"
  block:
    - "192.168.1.1"
    - "127.0.0.0/8"
  hostname_allow:
    - "*.acme-corp.com"   # Whitelist: only matching names may proceed
  hostname_block:
    - "*.facebook.com"    # Hard deny by name, overrides everything
```

The policy engine defaults `policy.default_allow` to false when the allow list is empty. Setting it true changes policy evaluation but does not itself change `block_all` or install blanket packet acceptance; the kernel still enforces the selected mode/rules. Hostname policy is an application-layer check, not an nftables name filter. See the [security model](../docs/security-model.md#hostname-policy) for its coverage and limitations.
