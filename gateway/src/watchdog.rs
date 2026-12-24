//! Watchdog — self-monitoring and emergency lockdown.
//!
//! On memory limit breach: flushes the audit log, removes the heartbeat
//! file, then exits. This ensures audit integrity is preserved even on
//! emergency shutdown (no partial WAL left unflushed).

use std::time::Duration;

use crate::audit::AuditLog;
use crate::clock;
use crate::config::GatewayConfig;
use crate::error::{Coded, ErrorCode, GatewayError, Result};
use crate::logging::{self, info};

/// Watchdog monitors gateway health and writes heartbeat.
///
/// Memory limit is checked via /proc/self/status (Linux-only).
/// On breach: audit log is flushed, heartbeat is removed, process exits.
pub struct Watchdog {
    heartbeat_path: String,
    interval: Duration,
    max_memory_mb: u64,
    audit: AuditLog,
}

impl Watchdog {
    pub fn new(cfg: &GatewayConfig, audit: AuditLog) -> Self {
        Self {
            heartbeat_path: cfg.watchdog.heartbeat_path.clone(),
            interval: Duration::from_secs(cfg.watchdog.heartbeat_interval_secs),
            max_memory_mb: cfg.watchdog.max_memory_mb,
            audit,
        }
    }

    /// Run the watchdog loop — heartbeat + health checks.
    pub async fn run(self) {
        info!(interval_secs = self.interval.as_secs(), "watchdog started");
        loop {
            tokio::time::sleep(self.interval).await;
            logging::if_failed("write_heartbeat", self.write_heartbeat());
            if let Some(rss_mb) = resident_memory_mb().filter(|mb| *mb > self.max_memory_mb) {
                self.halt(rss_mb).await;
            }
        }
    }

    fn write_heartbeat(&self) -> Result<()> {
        if let Some(parent) = std::path::Path::new(&self.heartbeat_path).parent() {
            std::fs::create_dir_all(parent).coded(ErrorCode::HeartbeatWrite)?;
        }
        std::fs::write(&self.heartbeat_path, clock::unix_secs().to_string())
            .coded(ErrorCode::HeartbeatWrite)
    }

    /// Flush the audit log so that its chain survives, take the heartbeat away so
    /// that monitors notice, and exit. The kernel rules stay in force.
    async fn halt(&self, rss_mb: u64) {
        let detail = format!("rss {rss_mb} MB, limit {} MB", self.max_memory_mb);
        logging::failure(
            "check_memory",
            &GatewayError::new(ErrorCode::MemoryLimit, detail),
        );
        logging::if_failed("flush_audit", self.audit.flush().await);
        logging::if_failed(
            "remove_heartbeat",
            std::fs::remove_file(&self.heartbeat_path).coded(ErrorCode::HeartbeatWrite),
        );
        std::process::exit(1);
    }
}

/// Resident set size from /proc/self/status, `None` where that does not exist.
fn resident_memory_mb() -> Option<u64> {
    let status = std::fs::read_to_string("/proc/self/status").ok()?;
    let line = status.lines().find(|line| line.starts_with("VmRSS:"))?;
    let kb: u64 = line.split_whitespace().nth(1)?.parse().ok()?;
    Some(kb / 1024)
}
