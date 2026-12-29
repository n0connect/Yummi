//! Applies the sandbox's egress rules to the kernel.
//!
//! The controller holds no rules of its own: it renders the plan it is handed by
//! the policy engine and commits it as one nft batch. Policy and kernel can only
//! disagree when a commit fails, and then the policy change is dropped too.
//!
//! Fail-closed guarantee:
//! - The lockdown ruleset is installed before the IPC socket opens.
//! - Rules survive the process (they are NOT removed on shutdown).
//! - `--cleanup` removes the table; only use it for maintenance.
//!
//! Requires CAP_NET_ADMIN (docker-compose.yml, gateway service).

use std::io::Write as _;
use std::process::{Command, Output, Stdio};
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Mutex, MutexGuard, PoisonError};

use crate::config::GatewayConfig;
use crate::error::{Coded, ErrorCode, GatewayError, Result};
use crate::logging::{self, info, warn};
use crate::network::{mac, ruleset::Ruleset};
use crate::policy::rules::EgressMode;
use crate::policy::EnforcementPlan;

const NFT_BIN: &str = "/usr/sbin/nft";

#[derive(Debug, Clone)]
pub struct EnforcementStatus {
    pub rules_active: bool,
    pub policy_kernel_consistent: bool,
    pub generation: u64,
    pub last_error: Option<GatewayError>,
}

/// What the last commit left behind. Guarded by one mutex, which also makes
/// kernel changes strictly sequential.
struct Applied {
    mode: EgressMode,
    last_error: Option<GatewayError>,
}

pub struct NftablesController {
    ruleset: Ruleset,
    ttl_normalize: Option<u8>,
    mac_randomization: bool,
    interface: String,
    generation: AtomicU64,
    applied: Mutex<Applied>,
}

impl NftablesController {
    pub fn new(cfg: &GatewayConfig) -> Self {
        let mut ruleset = Ruleset::new(cfg);
        if ruleset.internal_interface().is_none() {
            if let Some(ip) = ruleset.sandbox_ip() {
                if let Some(iface) = detect_route_interface(ip) {
                    info!(
                        sandbox_ip = %ip,
                        internal_interface = %iface,
                        "detected sandbox-facing interface for anti-spoofing enforcement"
                    );
                    ruleset = ruleset.with_internal_interface(Some(iface));
                }
            }
        }
        Self {
            ruleset,
            ttl_normalize: cfg.network.ttl_normalize,
            mac_randomization: cfg.network.mac_randomization,
            interface: cfg.network.interface.clone(),
            generation: AtomicU64::new(0),
            applied: Mutex::new(Applied {
                mode: EgressMode::BlockAll,
                last_error: None,
            }),
        }
    }

    /// Install the lockdown ruleset. Runs before anything can ask for egress.
    pub fn install_rules(&self) -> Result<()> {
        if self.mac_randomization {
            logging::if_failed("randomize_mac", mac::randomize(&self.interface));
        }
        self.apply(&EnforcementPlan::lockdown())?;
        info!(
            table = self.ruleset.table(),
            "nftables FORWARD rules installed (fail-closed)"
        );
        Ok(())
    }

    /// Replace the live table with what `plan` asks for. A plan the kernel
    /// rejects leaves the previous table untouched.
    pub fn apply(&self, plan: &EnforcementPlan) -> Result<()> {
        let mut applied = self.applied();
        let result = self.commit(plan);
        match &result {
            Ok(()) => {
                applied.mode = plan.mode;
                applied.last_error = None;
                self.generation.fetch_add(1, Ordering::SeqCst);
            }
            Err(err) => applied.last_error = Some(err.clone()),
        }
        result
    }

    fn commit(&self, plan: &EnforcementPlan) -> Result<()> {
        let script = self.ruleset.replacement(self.table_exists()?, plan);
        nft_script(&["-c", "-f", "-"], &script)?;
        nft_script(&["-f", "-"], &script)
    }

    pub fn enforcement_status(&self, policy_mode: EgressMode) -> EnforcementStatus {
        let rules_active = self.table_exists().unwrap_or_else(|err| {
            logging::failure("enforcement_status", &err);
            false
        });
        let applied = self.applied();
        EnforcementStatus {
            rules_active,
            policy_kernel_consistent: rules_active
                && applied.mode == policy_mode
                && applied.last_error.is_none(),
            generation: self.generation.load(Ordering::SeqCst),
            last_error: applied.last_error.clone(),
        }
    }

    /// Remove the gateway's table.
    /// WARN: sandbox traffic becomes unfiltered. Only for maintenance.
    pub fn cleanup(&self) -> Result<()> {
        let out = nft(&["delete", "table", "inet", self.ruleset.table()])
            .coded(ErrorCode::FilterCleanup)?;
        if !out.status.success() {
            return Err(GatewayError::new(ErrorCode::FilterCleanup, stderr(&out)));
        }
        warn!(
            table = self.ruleset.table(),
            "nftables rules removed — sandbox traffic UNCONTROLLED"
        );
        Ok(())
    }

    /// The configured TTL normalization (None = off).
    pub fn ttl_normalize(&self) -> Option<u8> {
        self.ttl_normalize
    }

    /// Whether egress MAC randomization is on.
    pub fn mac_randomization(&self) -> bool {
        self.mac_randomization
    }

    fn table_exists(&self) -> Result<bool> {
        let out = nft(&["list", "table", "inet", self.ruleset.table()])
            .coded(ErrorCode::FilterInspect)?;
        Ok(out.status.success())
    }

    /// `Applied` is only ever written whole, so a poisoned lock is still valid.
    fn applied(&self) -> MutexGuard<'_, Applied> {
        self.applied.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

fn nft(args: &[&str]) -> std::io::Result<Output> {
    Command::new(NFT_BIN).args(args).output()
}

/// Detect the local network interface used to reach `target` (e.g. `eth0` on
/// `yummi_internal` or `r91` in kernel netns tests) via `ip -o route get`.
fn detect_route_interface(target: std::net::IpAddr) -> Option<String> {
    let out = Command::new("ip")
        .args(["-o", "route", "get", &target.to_string()])
        .output()
        .ok()?;
    if !out.status.success() {
        return None;
    }
    let text = String::from_utf8_lossy(&out.stdout);
    let mut parts = text.split_whitespace();
    while let Some(tok) = parts.next() {
        if tok == "dev" {
            let iface = parts.next()?.trim();
            if !iface.is_empty() && iface != "lo" {
                return Some(iface.to_string());
            }
        }
    }
    None
}

/// Feed a ruleset to nft over stdin.
fn nft_script(args: &[&str], script: &str) -> Result<()> {
    let mut child = Command::new(NFT_BIN)
        .args(args)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .coded(ErrorCode::FilterApply)?;
    // Dropping stdin at the end of the statement closes it, which nft waits for.
    let written = match child.stdin.take() {
        Some(mut stdin) => stdin.write_all(script.as_bytes()),
        None => Ok(()), // stdin was piped above
    };
    // Reap the child first: when nft gives up early, its own message explains
    // the failure and the broken pipe does not.
    let out = child.wait_with_output().coded(ErrorCode::FilterApply)?;
    if !out.status.success() {
        return Err(GatewayError::new(ErrorCode::FilterApply, stderr(&out)));
    }
    written.coded(ErrorCode::FilterApply)
}

fn stderr(out: &Output) -> String {
    String::from_utf8_lossy(&out.stderr).trim().to_string()
}
