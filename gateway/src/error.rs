//! The gateway's error module: every failure path carries a registered code.
//!
//! A code is a stable identifier (it stands in logs, in the audit trail and in
//! support conversations, so it is never renamed once shipped), a severity and
//! the message an operator may see. System text (nft output, SQL, paths) is the
//! `detail` of a [`GatewayError`]: it goes to the log and never leaves over IPC.

use std::fmt;

/// How loudly a failure is logged.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Severity {
    /// The caller asked for something that is refused. Nothing is broken.
    Refused,
    /// A side effect was lost, but enforcement and the operation stand.
    Degraded,
    /// The operation failed.
    Failed,
}

/// Declares the registry once: the enum, its identifiers, severities and
/// messages cannot drift apart, and `ErrorCode::ALL` cannot miss an entry.
macro_rules! error_codes {
    ($($name:ident => $id:literal, $severity:ident, $message:literal;)+) => {
        /// Registered failure codes of the gateway.
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
        pub enum ErrorCode { $($name),+ }

        impl ErrorCode {
            /// Every registered code, for the registry test.
            pub const ALL: &'static [ErrorCode] = &[$(ErrorCode::$name),+];

            /// Stable identifier, e.g. `GW-NET-001`.
            pub const fn id(self) -> &'static str {
                match self { $(ErrorCode::$name => $id),+ }
            }

            pub const fn severity(self) -> Severity {
                match self { $(ErrorCode::$name => Severity::$severity),+ }
            }

            /// What the operator is told: what happened and what to do next.
            pub const fn message(self) -> &'static str {
                match self { $(ErrorCode::$name => $message),+ }
            }
        }
    };
}

error_codes! {
    ConfigRead => "GW-CFG-001", Failed, "The gateway configuration file could not be read. Check that it exists and is readable.";
    ConfigParse => "GW-CFG-002", Failed, "The gateway configuration is not valid. Correct the file and restart the gateway.";

    UnsupportedPlatform => "GW-SYS-001", Failed, "The gateway only runs on Linux. Start it through Docker Compose.";
    ShutdownSignal => "GW-SYS-002", Failed, "The gateway could not wait for its shutdown signal.";
    MemoryLimit => "GW-SYS-003", Failed, "The gateway exceeded its memory limit and is restarting. The last packet rules stay in force.";
    HeartbeatWrite => "GW-SYS-004", Degraded, "The gateway could not write its heartbeat file.";
    DirectoryCreate => "GW-SYS-005", Degraded, "A directory the gateway needs could not be created.";

    FilterApply => "GW-NET-001", Failed, "The packet filter rejected the change. Nothing was changed.";
    FilterInspect => "GW-NET-002", Failed, "The state of the packet filter could not be read.";
    FilterCleanup => "GW-NET-003", Failed, "The packet filter rules could not be removed.";
    MacRandomize => "GW-NET-004", Degraded, "The MAC address could not be randomized. The existing address stays in use.";
    ReconcileFailed => "GW-NET-005", Failed, "The packet filter no longer matched the policy and could not be repaired. Egress is locked down.";
    LockdownFailed => "GW-NET-006", Failed, "The emergency lockdown could not be applied to the packet filter. Restart the gateway.";
    ScopeEntryInvalid => "GW-NET-007", Degraded, "A network in the configured scope is not valid and was skipped.";

    AuditOpen => "GW-AUD-001", Failed, "The audit log could not be opened.";
    AuditWrite => "GW-AUD-002", Degraded, "An event could not be written to the audit log.";
    AuditRead => "GW-AUD-003", Failed, "The audit log could not be read.";
    AuditChainBroken => "GW-AUD-004", Failed, "The audit log was modified: its hash chain does not verify.";

    SocketBind => "GW-IPC-001", Failed, "The gateway socket could not be opened.";
    SocketPermission => "GW-IPC-002", Degraded, "The permissions of the gateway socket could not be set.";
    ConnectionFailed => "GW-IPC-003", Degraded, "The connection to the gateway was interrupted.";
    MessageTooLarge => "GW-IPC-004", Refused, "The request to the gateway is too large.";
    MessageInvalid => "GW-IPC-005", Refused, "The gateway did not understand the request. The orchestrator and the gateway may be different versions.";
    PermissionDenied => "GW-IPC-006", Refused, "This process may not change gateway rules.";
    PeerUnknown => "GW-IPC-007", Degraded, "The identity of the connecting process could not be read.";

    NetworkInvalid => "GW-RUL-001", Refused, "The network is not a valid address range. Use a form like 10.0.0.5/32.";
    TtlInvalid => "GW-RUL-002", Refused, "The lifetime of a rule has to be between 1 second and 24 hours.";
    TextTooLong => "GW-RUL-003", Refused, "The description of a rule may have at most 500 characters.";
    ReasonRequired => "GW-RUL-004", Refused, "A manual rule needs a reason.";
    RuleNotFound => "GW-RUL-005", Refused, "This rule does not exist or has already expired.";
    EgressModeInvalid => "GW-RUL-006", Refused, "Unknown egress mode. Use block_all, block_except_rules, allow_all or ask.";
    HostnamePatternInvalid => "GW-RUL-007", Refused, "The hostname pattern is not valid. Use a name like example.com or *.example.com.";
    HostnameListInvalid => "GW-RUL-008", Refused, "Unknown hostname list. Use allow or block.";
}

impl fmt::Display for ErrorCode {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.id())
    }
}

/// A coded failure. `Display` is the technical form for the log; what may leave
/// the process is [`ErrorCode::message`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct GatewayError {
    code: ErrorCode,
    detail: String,
}

pub type Result<T> = std::result::Result<T, GatewayError>;

impl GatewayError {
    pub fn new(code: ErrorCode, detail: impl fmt::Display) -> Self {
        Self {
            code,
            detail: detail.to_string(),
        }
    }

    pub fn code(&self) -> ErrorCode {
        self.code
    }

    pub fn detail(&self) -> &str {
        &self.detail
    }
}

impl From<ErrorCode> for GatewayError {
    fn from(code: ErrorCode) -> Self {
        Self::new(code, "")
    }
}

impl fmt::Display for GatewayError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        if self.detail.is_empty() {
            write!(f, "{}: {}", self.code.id(), self.code.message())
        } else {
            write!(f, "{}: {}", self.code.id(), self.detail)
        }
    }
}

impl std::error::Error for GatewayError {}

/// The one place where a system error (I/O, SQL, serialization, process)
/// becomes a coded one.
pub trait Coded<T> {
    fn coded(self, code: ErrorCode) -> Result<T>;
}

impl<T, E: fmt::Display> Coded<T> for std::result::Result<T, E> {
    fn coded(self, code: ErrorCode) -> Result<T> {
        self.map_err(|e| GatewayError::new(code, e))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::collections::HashSet;

    #[test]
    fn test_every_code_is_unique_and_has_a_message() {
        let mut ids = HashSet::new();
        for code in ErrorCode::ALL {
            assert!(ids.insert(code.id()), "duplicate identifier {code}");
            let parts: Vec<&str> = code.id().split('-').collect();
            assert!(
                parts.len() == 3
                    && parts[0] == "GW"
                    && parts[1].len() == 3
                    && parts[2].len() == 3
                    && parts[2].bytes().all(|b| b.is_ascii_digit()),
                "malformed identifier {code}"
            );
            assert!(code.message().ends_with('.'), "{code} has no full message");
        }
    }

    #[test]
    fn test_system_text_stays_in_the_detail() {
        let err = std::fs::read_to_string("/nonexistent/gateway.yaml")
            .coded(ErrorCode::ConfigRead)
            .unwrap_err();
        assert_eq!(err.code(), ErrorCode::ConfigRead);
        assert!(!err.detail().is_empty());
        assert!(!err.code().message().contains(err.detail()));
        assert!(err.to_string().starts_with("GW-CFG-001: "));
    }
}
