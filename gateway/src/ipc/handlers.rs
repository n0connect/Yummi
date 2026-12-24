//! Turns one IPC request into one response.
//!
//! This is the boundary that never lets a system error out: a failure is logged
//! here with its technical detail, and the caller gets its code and the message
//! registered for it.

use std::net::IpAddr;
use std::time::Instant;

use ipnet::IpNet;

use super::protocol::{AuditRowView, IpcRequest, IpcResponse, RuleView};
use crate::audit::AuditLog;
use crate::error::{Coded, ErrorCode, GatewayError, Result};
use crate::logging;
use crate::network::NftablesController;
use crate::policy::hostname::{HostnameList, HostnameVerdict};
use crate::policy::rules::{EgressMode, PolicyRule, RuleSource};
use crate::policy::{EgressVerdict, EnforcementPlan, PolicyEngine};

const MAX_TTL_SECS: u64 = 86_400;
const MAX_TEXT_LEN: usize = 500;
const MAX_HOSTNAME_LEN: usize = 253;

/// What a request is handled against.
struct Handler<'a> {
    policy: &'a PolicyEngine,
    ctrl: Option<&'a NftablesController>,
    audit: &'a AuditLog,
    peer_uid: Option<u32>,
    allowed_uids: &'a [u32],
    started_at: Instant,
}

pub(super) fn process_request(
    req: IpcRequest,
    policy: &PolicyEngine,
    peer_uid: Option<u32>,
    allowed_uids: &[u32],
    ctrl: Option<&NftablesController>,
    audit: &AuditLog,
    started_at: Instant,
) -> IpcResponse {
    let operation = req.name();
    let handler = Handler {
        policy,
        ctrl,
        audit,
        peer_uid,
        allowed_uids,
        started_at,
    };
    handler.dispatch(req).unwrap_or_else(|err| {
        logging::failure(operation, &err);
        error_response(err.code())
    })
}

/// What a caller may see of a failure: the code and its registered message.
pub(super) fn error_response(code: ErrorCode) -> IpcResponse {
    IpcResponse::Error {
        code: Some(code.id().to_string()),
        message: code.message().to_string(),
    }
}

impl Handler<'_> {
    fn dispatch(&self, req: IpcRequest) -> Result<IpcResponse> {
        if req.is_write() && !is_write_authorized(self.peer_uid, self.allowed_uids) {
            return Err(GatewayError::new(
                ErrorCode::PermissionDenied,
                format!("peer uid {:?}", self.peer_uid),
            ));
        }
        match req {
            IpcRequest::CheckScope { ip, purpose } => Ok(self.check_scope(ip, purpose)),
            IpcRequest::CheckHostname { host } => Ok(self.check_hostname(host)),
            IpcRequest::GetStatus => Ok(self.status()),
            IpcRequest::Ping => Ok(IpcResponse::Pong),
            IpcRequest::ListRules => Ok(IpcResponse::RuleList {
                rules: self
                    .policy
                    .list_rules()
                    .into_iter()
                    .map(rule_view)
                    .collect(),
            }),
            IpcRequest::GetAuditLog { limit } => self.audit_log(limit),
            IpcRequest::GetFingerprintConfig => Ok(IpcResponse::FingerprintConfig {
                ttl_normalize: self.ctrl.and_then(|c| c.ttl_normalize()),
                mac_randomization: self.ctrl.is_some_and(|c| c.mac_randomization()),
            }),
            IpcRequest::GetEgressMode => Ok(IpcResponse::EgressMode {
                mode: self.policy.egress_mode().as_str().to_string(),
            }),
            IpcRequest::GetHostnamePolicy => Ok(self.hostname_policy()),
            IpcRequest::AddTemporaryRule {
                network,
                ttl_secs,
                description,
            } => {
                let description =
                    description.unwrap_or_else(|| format!("Temporary rule: {network}"));
                self.add_rule(RuleSource::Agent, &network, ttl_secs, description)
            }
            IpcRequest::AddManualRule {
                network,
                ttl_secs,
                reason,
            } => {
                if reason.trim().is_empty() {
                    return Err(ErrorCode::ReasonRequired.into());
                }
                self.add_rule(RuleSource::Manual, &network, ttl_secs, reason)
            }
            IpcRequest::RemoveRule { rule_id } => self.remove_rule(rule_id),
            IpcRequest::SetEgressMode { mode } => self.set_egress_mode(&mode),
            IpcRequest::AddHostnameRule { list, pattern } => {
                self.edit_hostname(&list, &pattern, true)
            }
            IpcRequest::RemoveHostnameRule { list, pattern } => {
                self.edit_hostname(&list, &pattern, false)
            }
        }
    }

    /// Enforce a plan in the kernel. Without a controller (unit tests) the
    /// policy stands alone.
    fn enforce(&self, plan: &EnforcementPlan) -> Result<()> {
        self.ctrl.map_or(Ok(()), |c| c.apply(plan))
    }

    // ── Read-only ───────────────────────────────────────────────────────────

    /// A target that is not an IP (a bare hostname) is no error: the gateway has
    /// no resolver, so the egress mode alone decides about it.
    fn check_scope(&self, ip: String, purpose: Option<String>) -> IpcResponse {
        let verdict = match ip.parse::<IpAddr>() {
            Ok(addr) => self.policy.check_egress(addr),
            Err(_) => self.policy.check_egress_unresolved(),
        };
        // A refused or held target always leaves a trace, even though no packet
        // was ever sent. An allowed one is recorded when the caller says what it
        // is for, i.e. when a command is about to run against it.
        let reason = match (verdict, purpose) {
            (EgressVerdict::Allow, None) => None,
            (EgressVerdict::Allow, Some(purpose)) => Some(shorten(&purpose).to_string()),
            _ => Some("scope_check_rejected".to_string()),
        };
        if let Some(reason) = reason {
            self.audit.note_decision(
                "orchestrator",
                &ip,
                "scope_check",
                verdict.as_str(),
                &reason,
            );
        }
        IpcResponse::ScopeResult {
            ip,
            in_scope: verdict == EgressVerdict::Allow,
            verdict: verdict.as_str().to_string(),
        }
    }

    /// The orchestrator enforces a name-level block by not resolving the name.
    fn check_hostname(&self, host: String) -> IpcResponse {
        let verdict = self.policy.check_hostname(&host);
        if verdict == HostnameVerdict::Block {
            self.audit.note_decision(
                "orchestrator",
                &host,
                "hostname_check",
                verdict.as_str(),
                "hostname_blocked",
            );
        }
        IpcResponse::HostnameResult {
            host,
            verdict: verdict.as_str().to_string(),
        }
    }

    /// `level` has no multi-tier meaning anywhere in the gateway and stays 0.
    fn status(&self) -> IpcResponse {
        let enforcement = self
            .ctrl
            .map(|c| c.enforcement_status(self.policy.egress_mode()));
        let enforcement = enforcement.as_ref();
        IpcResponse::Status {
            level: 0,
            rules_active: enforcement.is_none_or(|s| s.rules_active),
            uptime_secs: self.started_at.elapsed().as_secs(),
            policy_kernel_consistent: enforcement.is_none_or(|s| s.policy_kernel_consistent),
            enforcement_generation: enforcement.map_or(0, |s| s.generation),
            last_reconcile_error: enforcement
                .and_then(|s| s.last_error.as_ref())
                .map(|e| format!("{}: {}", e.code().id(), e.code().message())),
        }
    }

    fn audit_log(&self, limit: usize) -> Result<IpcResponse> {
        let (rows, chain_verified) = self.audit.recent_rows(limit)?;
        Ok(IpcResponse::AuditLog {
            rows: rows
                .into_iter()
                .map(|r| AuditRowView {
                    id: r.id,
                    timestamp: r.timestamp,
                    src_ip: r.src_ip,
                    dst_ip: r.dst_ip,
                    decision: r.decision,
                    reason: r.reason,
                })
                .collect(),
            chain_verified,
        })
    }

    fn hostname_policy(&self) -> IpcResponse {
        let (allow, block) = self.policy.hostname_patterns();
        IpcResponse::HostnamePolicy { allow, block }
    }

    // ── Changes ─────────────────────────────────────────────────────────────

    fn add_rule(
        &self,
        source: RuleSource,
        network: &str,
        ttl_secs: u64,
        description: String,
    ) -> Result<IpcResponse> {
        let net: IpNet = network.parse().coded(ErrorCode::NetworkInvalid)?;
        if !(1..=MAX_TTL_SECS).contains(&ttl_secs) {
            return Err(GatewayError::new(ErrorCode::TtlInvalid, ttl_secs));
        }
        if description.len() > MAX_TEXT_LEN {
            return Err(GatewayError::new(ErrorCode::TextTooLong, description.len()));
        }
        let reason = format!("[{}] {description}", source.as_str());
        let (rule_id, expires_at) =
            self.policy
                .add_allow_after(source, net, ttl_secs, description, |plan| {
                    self.enforce(plan)
                })?;
        self.audit.note_rule_event(network, "rule_added", &reason);
        Ok(IpcResponse::RuleAdded {
            rule_id,
            expires_at,
            kernel_warning: None,
        })
    }

    fn remove_rule(&self, rule_id: String) -> Result<IpcResponse> {
        let removed = self
            .policy
            .remove_rule_after(&rule_id, |plan| self.enforce(plan))?;
        if removed.is_none() {
            return Err(GatewayError::new(
                ErrorCode::RuleNotFound,
                shorten(&rule_id),
            ));
        }
        self.audit
            .note_rule_event(&rule_id, "rule_removed", "[removed]");
        Ok(IpcResponse::RuleRemoved {
            rule_id,
            kernel_warning: None,
        })
    }

    fn set_egress_mode(&self, requested: &str) -> Result<IpcResponse> {
        let mode = EgressMode::parse(requested)
            .ok_or_else(|| GatewayError::new(ErrorCode::EgressModeInvalid, shorten(requested)))?;
        self.policy
            .set_egress_mode_after(mode, |plan| self.enforce(plan))?;
        self.audit.note_rule_event(
            "-",
            "egress_mode_set",
            &format!("[operator] mode={requested}"),
        );
        Ok(IpcResponse::EgressMode {
            mode: mode.as_str().to_string(),
        })
    }

    /// Add or remove a runtime hostname pattern. In memory only.
    fn edit_hostname(&self, list: &str, pattern: &str, add: bool) -> Result<IpcResponse> {
        let malformed = || GatewayError::new(ErrorCode::HostnamePatternInvalid, shorten(pattern));
        if pattern.is_empty() || pattern.len() > MAX_HOSTNAME_LEN {
            return Err(malformed());
        }
        let target = HostnameList::parse(list)
            .ok_or_else(|| GatewayError::new(ErrorCode::HostnameListInvalid, shorten(list)))?;
        let event = if add {
            if !self.policy.add_hostname_pattern(target, pattern) {
                return Err(malformed());
            }
            "hostname_rule_added"
        } else {
            self.policy.remove_hostname_pattern(target, pattern);
            "hostname_rule_removed"
        };
        self.audit
            .note_rule_event(pattern, event, &format!("[operator] list={list}"));
        Ok(self.hostname_policy())
    }
}

fn rule_view(rule: PolicyRule) -> RuleView {
    RuleView {
        id: rule.id,
        action: rule.action.as_str().to_string(),
        network: rule.network.to_string(),
        description: rule.description,
        expires_at: rule.expires_at,
        source: rule.source.as_str().to_string(),
    }
}

/// Caller-supplied text that goes into the log or the audit trail, bounded.
fn shorten(text: &str) -> &str {
    let mut end = text.len().min(MAX_TEXT_LEN);
    while !text.is_char_boundary(end) {
        end -= 1;
    }
    &text[..end]
}

/// Whether the peer may change rules.
fn is_write_authorized(peer_uid: Option<u32>, allowed_uids: &[u32]) -> bool {
    if allowed_uids.is_empty() {
        return true; // no restriction configured
    }
    match peer_uid {
        Some(uid) => allowed_uids.contains(&uid),
        // Outside Linux there are no peer credentials (development only).
        None => cfg!(not(target_os = "linux")),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn make_policy() -> PolicyEngine {
        let cfg = crate::config::ScopeConfig {
            allow: vec!["10.0.0.0/8".parse().unwrap()],
            block: vec![],
            ..Default::default()
        };
        PolicyEngine::new(&cfg)
    }

    #[test]
    fn test_process_scope_check() {
        let policy = make_policy();
        // The default mode is Block (fail-closed), under which nothing is in
        // scope. In Ask mode the per-IP allow list decides: an allow-listed IP
        // (10.0.0.1 ∈ 10.0.0.0/8) resolves to Allow → in_scope, while an
        // unlisted one would be NeedsApproval. This is the meaningful check of
        // "an allow-listed target is in scope" under the egress-mode model.
        policy.set_egress_mode(EgressMode::Ask);
        let audit = AuditLog::open(":memory:").expect("audit log");
        let resp = process_request(
            IpcRequest::CheckScope {
                ip: "10.0.0.1".to_string(),
                purpose: None,
            },
            &policy,
            None,
            &[],
            None,
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::ScopeResult {
                in_scope, verdict, ..
            } => {
                assert!(in_scope, "allow-listed IP should be in scope in Ask mode");
                assert_eq!(verdict, "allow");
            }
            _ => panic!("unexpected response"),
        }
    }

    fn make_hostname_policy() -> PolicyEngine {
        let cfg = crate::config::ScopeConfig {
            allow: vec![],
            block: vec![],
            hostname_allow: vec!["*.acme.com".to_string()],
            hostname_block: vec!["*.evil.com".to_string()],
        };
        PolicyEngine::new(&cfg)
    }

    #[test]
    fn test_check_hostname_verdicts_and_audit() {
        let policy = make_hostname_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");

        let verdict = |host: &str, audit: &AuditLog| -> String {
            match process_request(
                IpcRequest::CheckHostname {
                    host: host.to_string(),
                },
                &policy,
                None,
                &[],
                None,
                audit,
                std::time::Instant::now(),
            ) {
                IpcResponse::HostnameResult { verdict, .. } => verdict,
                other => panic!("unexpected response: {other:?}"),
            }
        };

        assert_eq!(verdict("api.acme.com", &audit), "allow"); // whitelisted
        assert_eq!(verdict("acme.com", &audit), "allow"); // apex covered
        assert_eq!(verdict("c2.evil.com", &audit), "block"); // blocklisted
        assert_eq!(verdict("random.com", &audit), "block"); // whitelist set, no match

        // Only the two blocks were audited (allows are not chained).
        let (rows, verified) = audit.recent_rows(10).expect("rows");
        assert!(verified, "audit chain must verify");
        assert_eq!(rows.len(), 2, "expected 2 hostname-block audit rows");
        assert!(rows.iter().all(|r| r.reason == "hostname_blocked"));
    }

    #[test]
    fn test_runtime_hostname_add_remove() {
        let policy = make_hostname_policy(); // allow=[*.acme.com], block=[*.evil.com]
        let audit = AuditLog::open(":memory:").expect("audit log");

        // Add to the block list at runtime → takes effect immediately.
        let resp = process_request(
            IpcRequest::AddHostnameRule {
                list: "block".into(),
                pattern: "*.tracker.com".into(),
            },
            &policy,
            Some(0),
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::HostnamePolicy { block, .. } => {
                assert!(
                    block.contains(&"*.tracker.com".to_string()),
                    "added pattern missing: {block:?}"
                );
            }
            other => panic!("unexpected: {other:?}"),
        }
        assert_eq!(
            policy.check_hostname("a.tracker.com"),
            crate::policy::hostname::HostnameVerdict::Block
        );

        // Remove it → no longer blocked (and since a whitelist is set, it
        // becomes a whitelist-miss → block, but not via the explicit blocklist).
        let resp = process_request(
            IpcRequest::RemoveHostnameRule {
                list: "block".into(),
                pattern: "*.tracker.com".into(),
            },
            &policy,
            Some(0),
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::HostnamePolicy { block, .. } => {
                assert!(
                    !block.contains(&"*.tracker.com".to_string()),
                    "removed pattern still present"
                );
            }
            other => panic!("unexpected: {other:?}"),
        }

        // Both edits were audited.
        let (rows, verified) = audit.recent_rows(10).expect("rows");
        assert!(verified);
        assert!(rows.iter().any(
            |r| r.reason.contains("hostname_rule_added") || r.decision == "hostname_rule_added"
        ));
    }

    #[test]
    fn test_hostname_edit_requires_authorized_uid() {
        let policy = make_hostname_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        // peer_uid 1000 not in allowlist [0] → denied.
        let resp = process_request(
            IpcRequest::AddHostnameRule {
                list: "block".into(),
                pattern: "*.x.com".into(),
            },
            &policy,
            Some(1000),
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        assert!(
            matches!(resp, IpcResponse::Error { .. }),
            "unauthorized edit must be denied"
        );
    }

    #[test]
    fn test_get_hostname_policy_returns_patterns() {
        let policy = make_hostname_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        match process_request(
            IpcRequest::GetHostnamePolicy,
            &policy,
            None,
            &[],
            None,
            &audit,
            std::time::Instant::now(),
        ) {
            IpcResponse::HostnamePolicy { allow, block } => {
                assert_eq!(allow, vec!["*.acme.com".to_string()]);
                assert_eq!(block, vec!["*.evil.com".to_string()]);
            }
            other => panic!("unexpected response: {other:?}"),
        }
    }

    #[test]
    fn test_process_ping() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let resp = process_request(
            IpcRequest::Ping,
            &policy,
            None,
            &[],
            None,
            &audit,
            std::time::Instant::now(),
        );
        assert!(matches!(resp, IpcResponse::Pong));
    }

    // A scope check that is not allowed must leave a hash-chained audit row —
    // the "proposed but blocked/queued" forensic trail. An allowed check must
    // not (it makes no security decision; the rule_added event covers it).
    #[test]
    fn test_scope_check_rejection_is_audited() {
        let policy = make_policy(); // allow-list = 10.0.0.0/8
        policy.set_egress_mode(EgressMode::Ask);
        let audit = AuditLog::open(":memory:").expect("audit log");

        // Out-of-scope target → needs_approval → audited.
        let _ = process_request(
            IpcRequest::CheckScope {
                ip: "8.8.8.8".to_string(),
                purpose: None,
            },
            &policy,
            None,
            &[],
            None,
            &audit,
            std::time::Instant::now(),
        );
        let (rows, verified) = audit.recent_rows(10).expect("rows");
        assert!(verified, "audit chain must verify");
        assert_eq!(
            rows.len(),
            1,
            "rejection should produce exactly one audit row"
        );
        assert_eq!(rows[0].decision, "needs_approval");
        assert_eq!(rows[0].dst_ip, "8.8.8.8");

        // In-scope target → allow → NOT audited (still just the one row).
        let _ = process_request(
            IpcRequest::CheckScope {
                ip: "10.0.0.1".to_string(),
                purpose: None,
            },
            &policy,
            None,
            &[],
            None,
            &audit,
            std::time::Instant::now(),
        );
        let (rows, _) = audit.recent_rows(10).expect("rows");
        assert_eq!(
            rows.len(),
            1,
            "an allowed scope check must not add an audit row"
        );
    }

    // Regression: GetStatus used to return a hardcoded uptime_secs: 0
    // regardless of how long the process had actually been running.
    #[test]
    fn test_get_status_reports_real_uptime() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let started_at = Instant::now() - std::time::Duration::from_secs(42);
        let resp = process_request(
            IpcRequest::GetStatus,
            &policy,
            None,
            &[],
            None,
            &audit,
            started_at,
        );
        match resp {
            IpcResponse::Status {
                uptime_secs,
                rules_active,
                ..
            } => {
                assert!(
                    uptime_secs >= 42,
                    "expected uptime_secs >= 42, got {uptime_secs}"
                );
                assert!(rules_active);
            }
            other => panic!("unexpected response: {other:?}"),
        }
    }

    #[test]
    fn test_write_denied_unknown_uid() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        // UID 9999 is not in the allowlist [0]
        let resp = process_request(
            IpcRequest::AddTemporaryRule {
                network: "1.2.3.0/24".to_string(),
                ttl_secs: 60,
                description: None,
            },
            &policy,
            Some(9999),
            &[0u32],
            None,
            &audit,
            std::time::Instant::now(),
        );
        assert!(matches!(resp, IpcResponse::Error { .. }));
    }

    #[test]
    fn test_write_allowed_root() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let resp = process_request(
            IpcRequest::AddTemporaryRule {
                network: "1.2.3.0/24".to_string(),
                ttl_secs: 60,
                description: None,
            },
            &policy,
            Some(0),
            &[0u32],
            None, // no live controller in unit tests
            &audit,
            std::time::Instant::now(),
        );
        assert!(matches!(resp, IpcResponse::RuleAdded { .. }));
    }

    // Regression for the bug where RemoveRule only updated the policy
    // engine's own bookkeeping — evaluate()/is_in_scope() correctly stopped
    // allowing the target immediately, but with no live controller wired at
    // all (the pre-fix state), removal had no way to ALSO revoke the kernel
    // element add_allowed_target had installed, so sandbox could still reach
    // it until the rule's original TTL naturally expired. This proves the
    // policy-engine side of a remove is unconditional (works with no
    // controller attached, same as production when ctrl is None) and that a
    // second removal / an unknown id both fail cleanly rather than panicking
    // or silently succeeding.
    #[test]
    fn test_remove_rule_revokes_policy_engine_scope() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");

        let add_resp = process_request(
            IpcRequest::AddTemporaryRule {
                network: "1.2.3.0/24".to_string(),
                ttl_secs: 60,
                description: None,
            },
            &policy,
            Some(0),
            &[0u32],
            None,
            &audit,
            std::time::Instant::now(),
        );
        let rule_id = match add_resp {
            IpcResponse::RuleAdded { rule_id, .. } => rule_id,
            other => panic!("expected RuleAdded, got {other:?}"),
        };
        assert!(policy.is_in_scope("1.2.3.4".parse().unwrap()));

        let remove_resp = process_request(
            IpcRequest::RemoveRule {
                rule_id: rule_id.clone(),
            },
            &policy,
            Some(0),
            &[0u32],
            None, // no live controller in unit tests — see test doc comment
            &audit,
            std::time::Instant::now(),
        );
        match remove_resp {
            IpcResponse::RuleRemoved {
                rule_id: removed_id,
                kernel_warning,
            } => {
                assert_eq!(removed_id, rule_id);
                assert!(
                    kernel_warning.is_none(),
                    "no controller attached — no kernel warning expected"
                );
            }
            other => panic!("expected RuleRemoved, got {other:?}"),
        }
        assert!(!policy.is_in_scope("1.2.3.4".parse().unwrap()));

        // Removing the same (now-gone) id again fails cleanly.
        let second_remove = process_request(
            IpcRequest::RemoveRule { rule_id },
            &policy,
            Some(0),
            &[0u32],
            None,
            &audit,
            std::time::Instant::now(),
        );
        assert!(matches!(second_remove, IpcResponse::Error { .. }));
    }

    #[test]
    fn test_is_write_authorized() {
        assert!(is_write_authorized(Some(0), &[0]));
        assert!(is_write_authorized(Some(1000), &[0, 1000]));
        assert!(!is_write_authorized(Some(9999), &[0]));
        assert!(is_write_authorized(None, &[])); // no restriction
    }

    #[test]
    fn test_list_rules_no_auth_required() {
        // make_policy() seeds one Config-source allow rule (10.0.0.0/8); adding
        // a manual rule brings the total to two. The point of this test is that
        // listing requires NO auth (peer_uid = None still returns a RuleList,
        // not an Error) and surfaces the manually-added rule.
        let policy = make_policy();
        policy.add_manual_allow("10.0.0.1/32".parse().unwrap(), 600, "test".to_string());
        let audit = AuditLog::open(":memory:").expect("audit log");
        let resp = process_request(
            IpcRequest::ListRules,
            &policy,
            None,
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::RuleList { rules } => {
                assert_eq!(rules.len(), 2, "expected 1 config rule + 1 manual rule");
                assert!(
                    rules
                        .iter()
                        .any(|r| r.source == "manual" && r.network == "10.0.0.1/32"),
                    "manual rule missing from list: {rules:?}"
                );
            }
            other => panic!("unexpected response: {other:?}"),
        }
    }

    #[test]
    fn test_add_manual_rule_denied_without_allowlisted_uid() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let resp = process_request(
            IpcRequest::AddManualRule {
                network: "10.0.0.1/32".to_string(),
                ttl_secs: 600,
                reason: "test".to_string(),
            },
            &policy,
            Some(9999), // not in allowed_uids
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::Error { code, .. } => {
                assert!(code.as_deref() == Some(ErrorCode::PermissionDenied.id()))
            }
            other => panic!("expected permission denied, got {other:?}"),
        }
    }

    #[test]
    fn test_add_manual_rule_rejects_empty_reason() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let resp = process_request(
            IpcRequest::AddManualRule {
                network: "10.0.0.1/32".to_string(),
                ttl_secs: 600,
                reason: "  ".to_string(),
            },
            &policy,
            Some(0),
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::Error { code, .. } => {
                assert!(code.as_deref() == Some(ErrorCode::ReasonRequired.id()))
            }
            other => panic!("expected reason-required error, got {other:?}"),
        }
    }

    #[test]
    fn test_get_fingerprint_config_reflects_controller_state() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let mut cfg = crate::config::GatewayConfig::test_default();
        cfg.network.ttl_normalize = Some(64);
        cfg.network.mac_randomization = true;
        let ctrl = NftablesController::new(&cfg);
        let resp = process_request(
            IpcRequest::GetFingerprintConfig,
            &policy,
            None,
            &[0],
            Some(&ctrl),
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::FingerprintConfig {
                ttl_normalize,
                mac_randomization,
            } => {
                assert_eq!(ttl_normalize, Some(64));
                assert!(mac_randomization);
            }
            other => panic!("unexpected response: {other:?}"),
        }
    }

    #[test]
    fn test_get_fingerprint_config_defaults_off_without_controller() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let resp = process_request(
            IpcRequest::GetFingerprintConfig,
            &policy,
            None,
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::FingerprintConfig {
                ttl_normalize,
                mac_randomization,
            } => {
                assert_eq!(ttl_normalize, None);
                assert!(!mac_randomization);
            }
            other => panic!("unexpected response: {other:?}"),
        }
    }

    #[test]
    fn test_set_egress_mode_denied_without_allowlisted_uid() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let resp = process_request(
            IpcRequest::SetEgressMode {
                mode: "allow".to_string(),
            },
            &policy,
            Some(9999), // not in allowed_uids
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::Error { code, .. } => {
                assert!(code.as_deref() == Some(ErrorCode::PermissionDenied.id()))
            }
            other => panic!("expected permission denied, got {other:?}"),
        }
        // mode must be unchanged (still default BlockAll)
        assert_eq!(policy.egress_mode(), EgressMode::BlockAll);
    }

    #[test]
    fn test_set_egress_mode_accepted_with_allowlisted_uid() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let resp = process_request(
            IpcRequest::SetEgressMode {
                mode: "allow_all".to_string(),
            },
            &policy,
            Some(0),
            &[0],
            None, // no live controller in unit tests
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::EgressMode { mode } => assert_eq!(mode, "allow_all"),
            other => panic!("expected EgressMode, got {other:?}"),
        }
        assert_eq!(policy.egress_mode(), EgressMode::AllowAll);
    }

    #[test]
    fn test_set_egress_mode_rejects_invalid_mode() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let resp = process_request(
            IpcRequest::SetEgressMode {
                mode: "wide-open".to_string(),
            },
            &policy,
            Some(0),
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::Error { code, .. } => {
                assert!(code.as_deref() == Some(ErrorCode::EgressModeInvalid.id()))
            }
            other => panic!("expected error, got {other:?}"),
        }
        assert_eq!(policy.egress_mode(), EgressMode::BlockAll);
    }

    #[test]
    fn test_get_egress_mode_returns_current() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let resp = process_request(
            IpcRequest::GetEgressMode,
            &policy,
            None,
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::EgressMode { mode } => assert_eq!(mode, "block_all"),
            other => panic!("expected EgressMode, got {other:?}"),
        }
        policy.set_egress_mode(EgressMode::Ask);
        let resp = process_request(
            IpcRequest::GetEgressMode,
            &policy,
            None,
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::EgressMode { mode } => assert_eq!(mode, "ask"),
            other => panic!("expected EgressMode, got {other:?}"),
        }
    }

    #[test]
    fn test_check_scope_verdict_allow_after_set_allow_mode() {
        // make_policy() allows 10.0.0.0/8 only; 8.8.8.8 is out of scope, so in
        // Block (default) it blocks. After switching to Allow, the verdict for
        // 8.8.8.8 becomes "allow".
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");

        let resp = process_request(
            IpcRequest::CheckScope {
                ip: "8.8.8.8".to_string(),
                purpose: None,
            },
            &policy,
            None,
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::ScopeResult {
                verdict, in_scope, ..
            } => {
                assert_eq!(verdict, "block");
                assert!(!in_scope);
            }
            other => panic!("unexpected response: {other:?}"),
        }

        let _ = process_request(
            IpcRequest::SetEgressMode {
                mode: "allow".to_string(),
            },
            &policy,
            Some(0),
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );

        let resp = process_request(
            IpcRequest::CheckScope {
                ip: "8.8.8.8".to_string(),
                purpose: None,
            },
            &policy,
            None,
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        match resp {
            IpcResponse::ScopeResult {
                verdict, in_scope, ..
            } => {
                assert_eq!(verdict, "allow");
                assert!(in_scope);
            }
            other => panic!("unexpected response: {other:?}"),
        }
    }

    #[test]
    fn test_set_egress_mode_writes_audit_row() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let _ = process_request(
            IpcRequest::SetEgressMode {
                mode: "ask".to_string(),
            },
            &policy,
            Some(0),
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        let (rows, _) = audit.recent_rows(10).expect("recent rows");
        assert_eq!(rows.len(), 1);
        assert_eq!(rows[0].decision, "egress_mode_set");
        assert!(rows[0].reason.contains("mode=ask"));
    }

    #[test]
    fn test_add_manual_rule_writes_audit_row() {
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let _ = process_request(
            IpcRequest::AddManualRule {
                network: "10.0.0.1/32".to_string(),
                ttl_secs: 600,
                reason: "emergency".to_string(),
            },
            &policy,
            Some(0),
            &[0],
            None,
            &audit,
            std::time::Instant::now(),
        );
        let (rows, _) = audit.recent_rows(10).expect("recent rows");
        assert_eq!(rows.len(), 1);
        assert_eq!(rows[0].decision, "rule_added");
        assert!(rows[0].reason.starts_with("[manual]"));
    }

    // A command that is about to run against an allowed target leaves a trace,
    // with what it was for; see test_scope_check_rejection_is_audited for a
    // plain question, which does not.
    #[test]
    fn test_allowed_scope_check_with_a_purpose_is_audited() {
        let policy = make_policy();
        policy.set_egress_mode(EgressMode::Ask);
        let audit = AuditLog::open(":memory:").expect("audit log");
        let _ = process_request(
            IpcRequest::CheckScope {
                ip: "10.0.0.1".to_string(),
                purpose: Some("é".repeat(MAX_TEXT_LEN)),
            },
            &policy,
            None,
            &[],
            None,
            &audit,
            Instant::now(),
        );
        let (rows, verified) = audit.recent_rows(10).expect("rows");
        assert!(verified);
        assert_eq!(rows.len(), 1);
        assert_eq!(rows[0].decision, "allow");
        assert!(rows[0].reason.len() <= MAX_TEXT_LEN);
    }

    #[test]
    fn test_rule_limits_are_refused_with_their_code() {
        let add = |network: &str, ttl_secs: u64, reason: &str| {
            let audit = AuditLog::open(":memory:").expect("audit log");
            let response = process_request(
                IpcRequest::AddManualRule {
                    network: network.to_string(),
                    ttl_secs,
                    reason: reason.to_string(),
                },
                &make_policy(),
                Some(0),
                &[0],
                None,
                &audit,
                Instant::now(),
            );
            match response {
                IpcResponse::Error { code, .. } => code,
                _ => None,
            }
        };
        let host = "203.0.113.7/32";
        let long = "x".repeat(MAX_TEXT_LEN + 1);
        for (network, ttl, reason, code) in [
            ("not a network", 60, "r", ErrorCode::NetworkInvalid),
            (host, 0, "r", ErrorCode::TtlInvalid),
            (host, MAX_TTL_SECS + 1, "r", ErrorCode::TtlInvalid),
            (host, 60, "  ", ErrorCode::ReasonRequired),
            (host, 60, long.as_str(), ErrorCode::TextTooLong),
        ] {
            assert_eq!(add(network, ttl, reason).as_deref(), Some(code.id()));
        }
        assert_eq!(add(host, MAX_TTL_SECS, "r"), None);
    }
}
