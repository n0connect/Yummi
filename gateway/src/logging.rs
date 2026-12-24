//! The gateway's log module: one sink, configured once.
//!
//! Every line is one JSON object on stdout, which Docker rotates (see the
//! `logging` section of docker-compose.yml). JSON encoding escapes line breaks
//! and control characters, so a value cannot forge a line. All other modules
//! take the macros from here and never print themselves.

use tracing_subscriber::EnvFilter;

use crate::error::{GatewayError, Severity};

pub use tracing::{debug, error, info, warn};

const DEFAULT_LEVEL: &str = "info";

/// Install the sink. `RUST_LOG` wins over the configured level; an invalid
/// level falls back to `info` rather than to silence.
pub fn init(level: &str) {
    let filter = EnvFilter::try_from_default_env()
        .or_else(|_| EnvFilter::try_new(level))
        .unwrap_or_else(|_| EnvFilter::new(DEFAULT_LEVEL));
    let installed = tracing_subscriber::fmt()
        .with_env_filter(filter)
        .json()
        .try_init();
    if installed.is_err() {
        debug!("log sink was already installed");
    }
}

/// Log a failure with its code. `operation` names what was attempted.
pub fn failure(operation: &str, err: &GatewayError) {
    let code = err.code().id();
    let detail = err.detail();
    let message = err.code().message();
    match err.code().severity() {
        Severity::Refused => info!(code, operation, detail, "{message}"),
        Severity::Degraded => warn!(code, operation, detail, "{message}"),
        Severity::Failed => error!(code, operation, detail, "{message}"),
    }
}

/// For a side effect whose loss must not fail the operation: log it and go on.
pub fn if_failed<T>(operation: &str, result: crate::error::Result<T>) {
    if let Err(err) = result {
        failure(operation, &err);
    }
}
