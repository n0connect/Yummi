//! Renders the complete nftables ruleset for one enforcement plan.
//!
//! Pure text generation: nothing here touches the kernel. The controller applies
//! the result as one atomic batch, so the kernel always holds exactly what one
//! consistent policy state asked for.

use std::fmt::Write as _;
use std::net::IpAddr;

use ipnet::IpNet;

use crate::clock;
use crate::config::GatewayConfig;
use crate::logging::warn;
use crate::policy::rules::EgressMode;
use crate::policy::EnforcementPlan;

const TARGET_SET_V4: &str = "allowed_targets";
const TARGET_SET_V6: &str = "allowed_targets_v6";
const MANUAL_SET_V4: &str = "manual_targets";
const MANUAL_SET_V6: &str = "manual_targets_v6";

/// Unconditional destination address floor rendered directly into nftables so
/// kernel enforcement matches `policy::is_always_blocked` in every mode,
/// including `allow_all` and `manual_targets` overrides.
const ALWAYS_BLOCKED_V4: &[&str] = &[
    "127.0.0.0/8",
    "169.254.0.0/16",
    "224.0.0.0/4",
    "100.64.0.0/10",
];
const ALWAYS_BLOCKED_V6: &[&str] = &[
    "::1/128",
    "fe80::/10",
    "ff00::/8",
    "::ffff:0:0/96",
];

/// The part of the ruleset that is fixed by the configuration.
pub struct Ruleset {
    table: String,
    forward_chain: String,
    input_chain: String,
    nat_chain: String,
    /// The only source that is filtered. `None` filters all forwarded traffic.
    sandbox_ip: Option<IpAddr>,
    /// The gateway interface facing the sandbox subnet (e.g. `eth0` on
    /// `yummi_internal`, or `r91` in kernel netns tests). When set, filtering
    /// is anchored on `iifname` with strict anti-spoofing so `CAP_NET_RAW`
    /// tools inside the sandbox cannot bypass lockdown by spoofing source IP.
    internal_interface: Option<String>,
    allow: Vec<IpNet>,
    block: Vec<IpNet>,
    /// Resolvers reachable over UDP/53 without an approval.
    dns_resolvers: Vec<IpAddr>,
    ttl_normalize: Option<u8>,
}

impl Ruleset {
    pub fn new(cfg: &GatewayConfig) -> Self {
        let configured = cfg.network.sandbox_ip.as_str();
        let sandbox_ip = configured.parse().ok();
        if sandbox_ip.is_none() && !configured.is_empty() {
            warn!(
                sandbox_ip = configured,
                "invalid sandbox_ip — applying rules to ALL forwarded traffic"
            );
        }
        let internal_interface = sanitize_iface(&cfg.network.internal_interface);
        Self {
            table: cfg.network.table_name.clone(),
            forward_chain: cfg.network.forward_chain.clone(),
            input_chain: format!("{}_input", cfg.network.table_name),
            nat_chain: cfg.network.nat_chain.clone(),
            sandbox_ip,
            internal_interface,
            allow: cfg.scope.allow.clone(),
            block: cfg.scope.block.clone(),
            dns_resolvers: cfg.network.dns_resolvers.clone(),
            ttl_normalize: cfg.network.ttl_normalize,
        }
    }

    pub fn with_internal_interface(mut self, iface: Option<String>) -> Self {
        self.internal_interface = iface.and_then(|s| sanitize_iface(&s));
        self
    }

    pub fn sandbox_ip(&self) -> Option<IpAddr> {
        self.sandbox_ip
    }

    pub fn internal_interface(&self) -> Option<&str> {
        self.internal_interface.as_deref()
    }

    pub fn table(&self) -> &str {
        &self.table
    }

    /// The batch that replaces a live table. Delete and recreate are committed
    /// together, so there is no unfiltered window and a rejected candidate
    /// leaves the old table in place.
    pub fn replacement(&self, table_exists: bool, plan: &EnforcementPlan) -> String {
        let mut script = String::new();
        if table_exists {
            line(
                &mut script,
                format_args!("delete table inet {}", self.table),
            );
        }
        script.push_str(&self.render(plan));
        script
    }

    pub fn render(&self, plan: &EnforcementPlan) -> String {
        let mut s = String::new();
        line(&mut s, format_args!("table inet {} {{", self.table));
        let targets = disjoint(&plan.targets);
        let manual_targets = disjoint(&plan.manual_targets);
        render_set(&mut s, TARGET_SET_V4, "ipv4_addr", &targets, false);
        render_set(&mut s, TARGET_SET_V6, "ipv6_addr", &targets, true);
        render_set(&mut s, MANUAL_SET_V4, "ipv4_addr", &manual_targets, false);
        render_set(&mut s, MANUAL_SET_V6, "ipv6_addr", &manual_targets, true);
        self.render_forward_chain(&mut s, plan);
        self.render_input_chain(&mut s);
        self.render_nat_chain(&mut s);
        s.push_str("}\n");
        s
    }

    /// FORWARD chain, first match wins:
    ///   1. Interface & anti-spoofing guard: pass what neither enters from the
    ///      sandbox interface nor carries the sandbox's address; on the sandbox
    ///      interface, drop any spoofed source IP or unexpected IP family.
    ///   2. Unconditional `is_always_blocked` address-class floor.
    ///   3. Operator `Manual` overrides (when not in `block_all`), keeping kernel
    ///      and policy-engine semantics aligned.
    ///   4. Configured block list.
    ///   5. Restricted modes: static allow list and active permits.
    ///   6. DNS to the configured resolvers, except in hard lockdown.
    ///   7. Blanket accept, if the plan leaves egress open.
    ///   8. Rate-limited log, then an unconditional drop.
    ///
    /// Sandbox packets never get a conntrack bypass: every packet re-evaluates
    /// the current scope, so a block, an expiry or a revocation also ends flows
    /// that are already established.
    fn render_forward_chain(&self, s: &mut String, plan: &EnforcementPlan) {
        line(s, format_args!("  chain {} {{", self.forward_chain));
        // policy accept: only the sandbox's unauthorized traffic is dropped.
        s.push_str("    type filter hook forward priority 0; policy accept;\n");

        if let (Some(ttl), Some(ip)) = (self.ttl_normalize, self.sandbox_ip) {
            let field = if ip.is_ipv6() {
                "ip6 hoplimit"
            } else {
                "ip ttl"
            };
            line(
                s,
                format_args!("    {} saddr {ip} {field} set {ttl}", family(ip)),
            );
        }
        match (self.internal_interface.as_deref(), self.sandbox_ip) {
            (Some(iface), Some(ip)) => {
                // Other containers and return traffic pass unchanged. What
                // carries the sandbox's address never does, whichever interface
                // it enters: Docker may name the interfaces anew on a reconnect,
                // and the interface alone would then leave the sandbox unfiltered.
                line(
                    s,
                    format_args!(
                        "    iifname != \"{iface}\" {} saddr != {ip} accept",
                        family(ip)
                    ),
                );
                // Anti-spoofing: a sandbox process with CAP_NET_RAW cannot
                // bypass lockdown by forging a different source IP or using
                // the other IP family.
                let other_proto = if ip.is_ipv6() { "ipv4" } else { "ipv6" };
                line(
                    s,
                    format_args!("    iifname \"{iface}\" meta nfproto {other_proto} counter drop"),
                );
                line(
                    s,
                    format_args!(
                        "    iifname \"{iface}\" {} saddr != {ip} counter drop",
                        family(ip)
                    ),
                );
            }
            (None, Some(ip)) => {
                line(s, format_args!("    {} saddr != {ip} accept", family(ip)));
            }
            // Without a source to tell apart, replies have to be let back in.
            (_, None) if plan.mode != EgressMode::BlockAll => {
                s.push_str("    ct direction reply ct state established,related accept\n");
            }
            (_, None) => {}
        }

        // Unconditional address-class floor (never overridable by manual or
        // allow_all modes).
        for net in ALWAYS_BLOCKED_V4 {
            line(s, format_args!("    ip daddr {net} drop"));
        }
        for net in ALWAYS_BLOCKED_V6 {
            line(s, format_args!("    ip6 daddr {net} drop"));
        }

        // Operator Manual overrides sit after the unconditional floor and
        // ahead of configured `scope.block` ranges, matching PolicyEngine.
        if plan.mode != EgressMode::BlockAll {
            line(s, format_args!("    ip daddr @{MANUAL_SET_V4} accept"));
            line(s, format_args!("    ip6 daddr @{MANUAL_SET_V6} accept"));
        }

        for net in &self.block {
            let rendered = net.to_string();
            if ALWAYS_BLOCKED_V4.contains(&rendered.as_str())
                || ALWAYS_BLOCKED_V6.contains(&rendered.as_str())
            {
                continue;
            }
            line(
                s,
                format_args!("    {} daddr {net} drop", family(net.addr())),
            );
        }
        if matches!(plan.mode, EgressMode::BlockExceptRules | EgressMode::Ask) {
            for net in &self.allow {
                line(
                    s,
                    format_args!("    {} daddr {net} accept", family(net.addr())),
                );
            }
            line(s, format_args!("    ip daddr @{TARGET_SET_V4} accept"));
            line(s, format_args!("    ip6 daddr @{TARGET_SET_V6} accept"));
        }
        if plan.mode != EgressMode::BlockAll {
            for ip in &self.dns_resolvers {
                line(
                    s,
                    format_args!("    {} daddr {ip} udp dport 53 accept", family(*ip)),
                );
            }
        }
        if let (true, Some(ip)) = (plan.leaves_egress_open(), self.sandbox_ip) {
            line(s, format_args!("    {} saddr {ip} accept", family(ip)));
        }

        // Logging may be limited; the final deny must match every packet.
        s.push_str("    limit rate 5/minute log prefix \"yummi_gateway_drop: \"\n");
        s.push_str("    counter drop\n");
        s.push_str("  }\n\n");
    }

    /// Protects the gateway container's own network stack from unsolicited
    /// connections originating from the sandbox (gateway exposes only a Unix
    /// domain socket, never a TCP/UDP service to sandbox).
    fn render_input_chain(&self, s: &mut String) {
        let Some(ip) = self.sandbox_ip else {
            return;
        };
        line(s, format_args!("  chain {} {{", self.input_chain));
        s.push_str("    type filter hook input priority 0; policy accept;\n");
        s.push_str("    iifname \"lo\" accept\n");
        if ip.is_ipv6() {
            // Preserve IPv6 Neighbor Discovery so sandbox can resolve the gateway's MAC.
            s.push_str(
                "    icmpv6 type { nd-neighbor-solicit, nd-neighbor-advert, nd-router-solicit, nd-router-advert } accept\n",
            );
        }
        if let Some(iface) = self.internal_interface.as_deref() {
            let other_proto = if ip.is_ipv6() { "ipv4" } else { "ipv6" };
            line(
                s,
                format_args!("    iifname \"{iface}\" meta nfproto {other_proto} counter drop"),
            );
        }
        line(
            s,
            format_args!("    {} saddr {ip} counter drop", family(ip)),
        );
        s.push_str("  }\n\n");
    }

    /// Rewrites the sandbox's source address to the gateway's, so that external
    /// hosts answer to the gateway. Needed because the gateway is the sandbox's
    /// default route.
    fn render_nat_chain(&self, s: &mut String) {
        line(s, format_args!("  chain {} {{", self.nat_chain));
        s.push_str("    type nat hook postrouting priority 100;\n");
        if let Some(ip) = self.sandbox_ip {
            line(s, format_args!("    {} saddr {ip} masquerade", family(ip)));
        }
        s.push_str("  }\n");
    }
}

fn sanitize_iface(raw: &str) -> Option<String> {
    let trimmed = raw.trim();
    if trimmed.is_empty()
        || trimmed.len() > 15
        || !trimmed
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'-' | b'_' | b'.'))
    {
        return None;
    }
    Some(trimmed.to_string())
}

fn line(s: &mut String, text: std::fmt::Arguments<'_>) {
    // Writing to a String cannot fail.
    let _ = writeln!(s, "{text}");
}

fn family(ip: IpAddr) -> &'static str {
    if ip.is_ipv6() {
        "ip6"
    } else {
        "ip"
    }
}

/// `flags interval` takes CIDRs; `timeout` lets the kernel expire a permit on
/// its own, even if the gateway process is gone.
fn render_set(s: &mut String, name: &str, addr_type: &str, targets: &[(IpNet, i64)], v6: bool) {
    line(s, format_args!("  set {name} {{"));
    line(s, format_args!("    type {addr_type}"));
    s.push_str("    flags interval, timeout\n");
    let now = clock::unix_secs();
    let elements: Vec<String> = targets
        .iter()
        .filter(|(net, expires_at)| matches!(net, IpNet::V6(_)) == v6 && *expires_at > now)
        .map(|(net, expires_at)| format!("{} timeout {}s", element(net), expires_at - now))
        .collect();
    if !elements.is_empty() {
        line(
            s,
            format_args!("    elements = {{ {} }}", elements.join(", ")),
        );
    }
    s.push_str("  }\n\n");
}

/// A host is written without its prefix, a network with it.
fn element(net: &IpNet) -> String {
    if net.prefix_len() == net.max_prefix_len() {
        net.addr().to_string()
    } else {
        net.trunc().to_string()
    }
}

/// nft rejects a set whose intervals overlap, and a rejected ruleset means an
/// emergency lockdown. Of overlapping permits only the broadest is rendered; a
/// narrower one that outlives it returns with the next reconciliation, and until
/// then its packets are dropped.
fn disjoint(targets: &[(IpNet, i64)]) -> Vec<(IpNet, i64)> {
    let mut sorted = targets.to_vec();
    sorted.sort_by_key(|(net, expires_at)| (net.prefix_len(), net.trunc(), -expires_at));
    let mut kept: Vec<(IpNet, i64)> = Vec::with_capacity(sorted.len());
    for (net, expires_at) in sorted {
        if !kept.iter().any(|(broader, _)| broader.contains(&net)) {
            kept.push((net, expires_at));
        }
    }
    kept
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::config::{
        GatewayConfig, IpcConfig, LoggingConfig, NetworkConfig, PolicyConfig, ScopeConfig,
        WatchdogConfig,
    };

    const SANDBOX_IP: &str = "172.20.0.10";

    fn plan(mode: EgressMode, targets: &[(&str, i64)]) -> EnforcementPlan {
        EnforcementPlan {
            mode,
            targets: targets
                .iter()
                .map(|(net, expires_at)| (net.parse().unwrap(), *expires_at))
                .collect(),
            manual_targets: Vec::new(),
            default_open: false,
        }
    }

    fn render(rules: &Ruleset, mode: EgressMode) -> String {
        rules.render(&plan(mode, &[]))
    }

    fn test_config() -> GatewayConfig {
        GatewayConfig {
            scope: ScopeConfig {
                allow: vec![
                    "10.0.0.0/24".parse().unwrap(),
                    "192.168.1.0/24".parse().unwrap(),
                ],
                block: vec![
                    "127.0.0.0/8".parse().unwrap(),
                    "169.254.0.0/16".parse().unwrap(),
                ],
                ..Default::default()
            },
            policy: PolicyConfig::default(),
            logging: LoggingConfig {
                level: "info".to_string(),
                audit_db: ":memory:".to_string(),
            },
            ipc: IpcConfig {
                socket_path: std::env::temp_dir()
                    .join("yummi-test.sock")
                    .to_string_lossy()
                    .to_string(),
                socket_mode: 0o600,
            },
            watchdog: WatchdogConfig::default(),
            network: NetworkConfig {
                table_name: "yummi_gateway".to_string(),
                forward_chain: "yummi_forward".to_string(),
                nat_chain: "yummi_nat".to_string(),
                interface: String::new(),
                internal_interface: String::new(),
                dns_resolvers: vec!["1.1.1.1".parse().unwrap()],
                sandbox_ip: SANDBOX_IP.to_string(),
                ttl_normalize: None,
                mac_randomization: false,
            },
        }
    }

    #[test]
    fn test_replacement_ruleset_deletes_and_recreates_in_one_transaction() {
        let rules = Ruleset::new(&test_config());
        let script = rules.replacement(true, &EnforcementPlan::lockdown());
        assert!(script.starts_with("delete table inet yummi_gateway\n"));
        assert!(script.contains("\ntable inet yummi_gateway {"));
    }

    #[test]
    fn test_candidate_mode_render_does_not_publish_unapplied_policy() {
        let rules = Ruleset::new(&test_config());
        let candidate = render(&rules, EgressMode::AllowAll);
        assert!(candidate.contains("ip saddr 172.20.0.10 accept"));
        assert!(!render(&rules, EgressMode::BlockAll).contains("ip saddr 172.20.0.10 accept"));
    }

    #[test]
    fn test_mode_rebuild_preserves_unexpired_dynamic_targets() {
        let rules = Ruleset::new(&test_config());
        let candidate = rules.render(&plan(
            EgressMode::Ask,
            &[("203.0.113.7/32", clock::unix_secs() + 120)],
        ));
        assert!(candidate.contains("elements = { 203.0.113.7 timeout"));
        assert!(candidate.contains("ip daddr @allowed_targets accept"));
    }

    #[test]
    fn test_ruleset_forward_chain() {
        let rules = Ruleset::new(&test_config());
        // Ask mode: allow-list mechanics (static + dynamic) are rendered.
        // Block mode deliberately omits them — see test_block_mode_excludes_all_allow_rules.
        let ruleset = render(&rules, EgressMode::Ask);

        assert!(ruleset.contains("table inet yummi_gateway"));
        assert!(ruleset.contains("chain yummi_forward"));
        assert!(ruleset.contains("chain yummi_nat"));
        assert!(ruleset.contains("hook forward"));
        assert!(ruleset.contains("hook postrouting"));
        // dynamic targets set
        assert!(ruleset.contains("set allowed_targets"));
        assert!(ruleset.contains("set allowed_targets_v6"));
        assert!(ruleset.contains("flags interval, timeout"));
        assert!(ruleset.contains("ip daddr @allowed_targets accept"));
        assert!(ruleset.contains("ip6 daddr @allowed_targets_v6 accept"));
    }

    #[test]
    fn test_ruleset_block_before_allow() {
        let rules = Ruleset::new(&test_config());
        let ruleset = render(&rules, EgressMode::Ask);

        let block_pos = ruleset.find("127.0.0.0/8").unwrap();
        let allow_pos = ruleset.find("10.0.0.0/24").unwrap();
        assert!(
            block_pos < allow_pos,
            "block rules must precede allow rules"
        );
    }

    #[test]
    fn test_ruleset_cidr_family_prefix() {
        let rules = Ruleset::new(&test_config());
        let ruleset = render(&rules, EgressMode::Ask);

        // IPv4 uses `ip daddr`, not `ip6 daddr`
        assert!(ruleset.contains("ip daddr 127.0.0.0/8 drop"));
        assert!(ruleset.contains("ip daddr 10.0.0.0/24 accept"));
        assert!(!ruleset.contains("ip6 daddr 127.0.0.0/8"));
    }

    // Config-level parity check: an IPv6 unique-local block entry (the
    // RFC4193 analogue of RFC1918, e.g. the fc00::/7 entry shipped in
    // gateway/config/default.yaml) must render as an `ip6 daddr ... drop`
    // rule, the same as an IPv4 private range does — proving the block list
    // isn't silently IPv4-only.
    #[test]
    fn test_ruleset_ipv6_block_cidr_renders_as_ip6_drop() {
        let mut cfg = test_config();
        cfg.scope.block.push("fc00::/7".parse().unwrap());
        let rules = Ruleset::new(&cfg);
        let ruleset = render(&rules, EgressMode::BlockAll);

        assert!(ruleset.contains("ip6 daddr fc00::/7 drop"));
        assert!(!ruleset.contains("ip daddr fc00::/7"));
    }

    #[test]
    fn test_ruleset_dns_is_blocked_during_lockdown() {
        let rules = Ruleset::new(&test_config());
        assert!(!render(&rules, EgressMode::BlockAll).contains("udp dport 53 accept"));
        assert!(
            !render(&rules, EgressMode::BlockAll).contains("ct state established,related accept")
        );
        assert!(render(&rules, EgressMode::Ask).contains("udp dport 53 accept"));
    }

    #[test]
    fn test_ruleset_nat_masquerade() {
        let rules = Ruleset::new(&test_config());
        let ruleset = render(&rules, EgressMode::BlockAll);
        assert!(ruleset.contains("masquerade"));
        assert!(ruleset.contains("ip saddr 172.20.0.10 masquerade"));
    }

    /// The elements rendered into the named set.
    fn elements(targets: &[(&str, i64)], set: &str) -> Vec<String> {
        let ruleset = Ruleset::new(&test_config()).render(&plan(EgressMode::Ask, targets));
        let body = ruleset.split(&format!("set {set} {{")).nth(1).unwrap();
        let body = body.split("\n  }").next().unwrap();
        match body.split("elements = { ").nth(1) {
            Some(list) => list
                .trim_end_matches(" }")
                .split(", ")
                .map(|e| e.split(" timeout ").next().unwrap().to_string())
                .collect(),
            None => vec![],
        }
    }

    fn later(secs: i64) -> i64 {
        clock::unix_secs() + secs
    }

    #[test]
    fn test_target_element_v4_host_vs_subnet() {
        let host = [("1.2.3.4/32", later(60))];
        assert_eq!(elements(&host, "allowed_targets"), ["1.2.3.4"]);
        assert!(elements(&host, "allowed_targets_v6").is_empty());

        let subnet = [("10.0.0.0/24", later(60))];
        assert_eq!(elements(&subnet, "allowed_targets"), ["10.0.0.0/24"]);
    }

    #[test]
    fn test_target_element_v6_host_vs_subnet() {
        let host = [("2001:db8::1/128", later(60))];
        assert_eq!(elements(&host, "allowed_targets_v6"), ["2001:db8::1"]);
        assert!(elements(&host, "allowed_targets").is_empty());

        let subnet = [("2001:db8::/32", later(60))];
        assert_eq!(elements(&subnet, "allowed_targets_v6"), ["2001:db8::/32"]);
    }

    // nft refuses a set with overlapping intervals, and a refused ruleset ends in
    // an emergency lockdown: an operator's /24 plus one approved host inside it
    // must therefore never be rendered side by side.
    #[test]
    fn test_overlapping_permits_render_only_the_broadest() {
        let targets = [
            ("203.0.113.7/32", later(600)),
            ("203.0.113.0/24", later(60)),
            ("203.0.113.7/32", later(30)),
            ("198.51.100.1/32", later(60)),
            ("2001:db8::1/128", later(60)),
        ];
        let mut v4 = elements(&targets, "allowed_targets");
        v4.sort();
        assert_eq!(v4, ["198.51.100.1", "203.0.113.0/24"]);
        assert_eq!(elements(&targets, "allowed_targets_v6"), ["2001:db8::1"]);
    }

    #[test]
    fn test_same_network_keeps_the_longest_permit() {
        let ruleset = Ruleset::new(&test_config()).render(&plan(
            EgressMode::Ask,
            &[
                ("203.0.113.7/32", later(30)),
                ("203.0.113.7/32", later(900)),
            ],
        ));
        assert_eq!(ruleset.matches("203.0.113.7").count(), 1);
        assert!(ruleset.contains("timeout 900s") || ruleset.contains("timeout 899s"));
    }

    #[test]
    fn test_expired_permit_is_not_rendered() {
        let targets = [("203.0.113.7/32", later(-1)), ("203.0.113.8/32", later(0))];
        assert!(elements(&targets, "allowed_targets").is_empty());
    }

    // UDP/53 to anywhere would be an open channel out of a restricted mode.
    #[test]
    fn test_dns_exception_is_limited_to_the_configured_resolvers() {
        let mut cfg = test_config();
        cfg.network.dns_resolvers =
            vec!["1.1.1.1".parse().unwrap(), "2606:4700::1".parse().unwrap()];
        for mode in [EgressMode::BlockExceptRules, EgressMode::Ask] {
            let ruleset = render(&Ruleset::new(&cfg), mode);
            assert!(ruleset.contains("    ip daddr 1.1.1.1 udp dport 53 accept\n"));
            assert!(ruleset.contains("    ip6 daddr 2606:4700::1 udp dport 53 accept\n"));
            assert!(!ruleset.contains("    udp dport 53 accept"));
        }
        cfg.network.dns_resolvers.clear();
        assert!(!render(&Ruleset::new(&cfg), EgressMode::Ask).contains("dport 53"));
    }

    // `policy.default_allow` with no allow rule: the policy says allow, so the
    // kernel has to agree, but never during lockdown.
    #[test]
    fn test_default_open_plan_accepts_except_in_lockdown() {
        let rules = Ruleset::new(&test_config());
        let blanket = "ip saddr 172.20.0.10 accept";
        for (mode, open) in [
            (EgressMode::Ask, true),
            (EgressMode::BlockExceptRules, true),
            (EgressMode::BlockAll, false),
        ] {
            let plan = EnforcementPlan {
                default_open: true,
                ..plan(mode, &[])
            };
            assert_eq!(rules.render(&plan).contains(blanket), open, "{mode}");
        }
    }

    #[test]
    fn test_build_ruleset_includes_ttl_normalize_when_configured() {
        let mut cfg = test_config();
        cfg.network.sandbox_ip = "172.20.0.10".to_string();
        cfg.network.ttl_normalize = Some(64);
        let rules = Ruleset::new(&cfg);
        let ruleset = render(&rules, EgressMode::BlockAll);
        assert!(ruleset.contains("ip saddr 172.20.0.10 ip ttl set 64"));
    }

    #[test]
    fn test_build_ruleset_omits_ttl_normalize_when_unset() {
        let mut cfg = test_config();
        cfg.network.sandbox_ip = "172.20.0.10".to_string();
        cfg.network.ttl_normalize = None;
        let rules = Ruleset::new(&cfg);
        let ruleset = render(&rules, EgressMode::BlockAll);
        assert!(!ruleset.contains("ip ttl set"));
    }

    #[test]
    fn test_blanket_accept_only_in_allow_mode() {
        // BlockAll (default): no blanket sandbox-saddr accept.
        let rules = Ruleset::new(&test_config());
        let blanket = "ip saddr 172.20.0.10 accept";
        assert!(
            !render(&rules, EgressMode::BlockAll).contains(blanket),
            "BlockAll mode must NOT emit a blanket sandbox accept"
        );

        // BlockExceptRules: no blanket accept.
        assert!(
            !render(&rules, EgressMode::BlockExceptRules).contains(blanket),
            "BlockExceptRules mode must NOT emit a blanket sandbox accept"
        );

        // Ask: still no blanket accept.
        assert!(
            !render(&rules, EgressMode::Ask).contains(blanket),
            "Ask mode must NOT emit a blanket sandbox accept"
        );

        // AllowAll: blanket accept present, and it precedes the final drop.
        let ruleset = render(&rules, EgressMode::AllowAll);
        assert!(
            ruleset.contains(blanket),
            "AllowAll mode must emit a blanket sandbox accept"
        );
        let accept_pos = ruleset.find(blanket).unwrap();
        let drop_pos = ruleset.find("yummi_gateway_drop").unwrap();
        assert!(
            accept_pos < drop_pos,
            "blanket accept must precede the fail-closed final drop"
        );
    }

    #[test]
    fn test_ruleset_no_sandbox_ip_no_saddr_filter() {
        let mut cfg = test_config();
        cfg.network.sandbox_ip = String::new();
        let rules = Ruleset::new(&cfg);
        let ruleset = render(&rules, EgressMode::BlockAll);
        // Without sandbox_ip, no source-IP pass-through rule for other containers
        assert!(!ruleset.contains("ip saddr !="));
    }

    #[test]
    fn test_block_all_mode_excludes_all_allow_rules() {
        let rules = Ruleset::new(&test_config()); // default mode: BlockAll
        let ruleset = render(&rules, EgressMode::BlockAll);

        // In BlockAll mode, allow list is NOT emitted (complete lockdown)
        assert!(
            !ruleset.contains("10.0.0.0/24 accept") && !ruleset.contains("192.168.1.0/24 accept"),
            "BlockAll mode must NOT emit the static config allow list:\n{ruleset}"
        );
        assert!(
            !ruleset.contains("@allowed_targets accept")
                && !ruleset.contains("@allowed_targets_v6 accept"),
            "BlockAll mode must NOT emit the dynamic allowed_targets set:\n{ruleset}"
        );
        assert!(
            !ruleset.contains(&format!("ip saddr {} accept", SANDBOX_IP)),
            "BlockAll mode must not emit a blanket accept-all line:\n{ruleset}"
        );
        assert!(ruleset.contains("ip daddr 127.0.0.0/8 drop"));
        assert!(!ruleset.contains("udp dport 53 accept"));
    }

    #[test]
    fn test_block_except_rules_mode_honors_explicit_allow_rules() {
        let rules = Ruleset::new(&test_config());
        let ruleset = render(&rules, EgressMode::BlockExceptRules);

        assert!(
            ruleset.contains("10.0.0.0/24 accept") && ruleset.contains("192.168.1.0/24 accept"),
            "BlockExceptRules mode must honor the static config allow list:\n{ruleset}"
        );
        assert!(
            ruleset.contains("@allowed_targets accept")
                && ruleset.contains("@allowed_targets_v6 accept"),
            "BlockExceptRules mode must honor the dynamic allowed_targets set:\n{ruleset}"
        );
        assert!(
            !ruleset.contains(&format!("ip saddr {} accept", SANDBOX_IP)),
            "BlockExceptRules mode must not emit a blanket accept-all line:\n{ruleset}"
        );
        assert!(ruleset.contains("ip daddr 127.0.0.0/8 drop"));
        assert!(ruleset.contains("udp dport 53 accept"));
    }

    #[test]
    fn test_ask_mode_still_emits_allow_rules() {
        let rules = Ruleset::new(&test_config());
        let ruleset = render(&rules, EgressMode::Ask);

        assert!(ruleset.contains("10.0.0.0/24 accept"));
        assert!(ruleset.contains("@allowed_targets accept"));
        assert!(ruleset.contains("@allowed_targets_v6 accept"));
    }

    #[test]
    fn test_internal_interface_enforces_anti_spoofing_and_input_drop() {
        let mut cfg = test_config();
        cfg.network.internal_interface = "eth0".to_string();
        let rules = Ruleset::new(&cfg);
        let ruleset = render(&rules, EgressMode::BlockAll);

        assert!(ruleset.contains("iifname != \"eth0\" ip saddr != 172.20.0.10 accept"));
        assert!(
            !ruleset.contains("iifname != \"eth0\" accept"),
            "the interface name alone lets the sandbox pass"
        );
        assert!(ruleset.contains("iifname \"eth0\" meta nfproto ipv6 counter drop"));
        assert!(ruleset.contains("iifname \"eth0\" ip saddr != 172.20.0.10 counter drop"));
        assert!(ruleset.contains("chain yummi_gateway_input"));
        assert!(ruleset.contains("hook input"));
        assert!(ruleset.contains("ip saddr 172.20.0.10 counter drop"));
    }

    #[test]
    fn test_always_blocked_floor_and_manual_override_ordering() {
        let mut cfg = test_config();
        cfg.scope.block.push("10.0.0.0/8".parse().unwrap());
        let rules = Ruleset::new(&cfg);
        let p = EnforcementPlan {
            mode: EgressMode::BlockExceptRules,
            targets: vec![("10.0.0.5/32".parse().unwrap(), clock::unix_secs() + 120)],
            manual_targets: vec![("10.0.0.5/32".parse().unwrap(), clock::unix_secs() + 120)],
            default_open: false,
        };
        let ruleset = rules.render(&p);

        // Unconditional floor includes CGNAT and IPv6 classes.
        for must_drop in [
            "ip daddr 127.0.0.0/8 drop",
            "ip daddr 169.254.0.0/16 drop",
            "ip daddr 100.64.0.0/10 drop",
            "ip6 daddr ::1/128 drop",
            "ip6 daddr fe80::/10 drop",
            "ip6 daddr ::ffff:0:0/96 drop",
        ] {
            assert!(ruleset.contains(must_drop), "missing floor {must_drop}");
        }

        // Manual override sits AFTER unconditional floor and BEFORE configured RFC1918 block.
        let floor_pos = ruleset.find("ip6 daddr ::ffff:0:0/96 drop").unwrap();
        let manual_pos = ruleset.find("ip daddr @manual_targets accept").unwrap();
        let block_pos = ruleset.find("ip daddr 10.0.0.0/8 drop").unwrap();
        assert!(floor_pos < manual_pos && manual_pos < block_pos);

        // BlockAll must never emit @manual_targets accept.
        let lockdown = rules.render(&EnforcementPlan {
            mode: EgressMode::BlockAll,
            ..p
        });
        assert!(!lockdown.contains("@manual_targets accept"));
    }
}
