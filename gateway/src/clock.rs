//! Wall-clock time as the gateway stores it.
//!
//! A clock before 1970 reads as 0: rules then look unexpired to the policy and
//! the kernel alike, and an audit row keeps its place in the chain by its id.

use std::time::{Duration, SystemTime, UNIX_EPOCH};

fn since_epoch() -> Duration {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or_default()
}

/// Unix time in seconds, the unit of rule expiry.
pub fn unix_secs() -> i64 {
    i64::try_from(since_epoch().as_secs()).unwrap_or(i64::MAX)
}

/// Unix time in nanoseconds, the unit of audit rows.
pub fn unix_nanos() -> i64 {
    i64::try_from(since_epoch().as_nanos()).unwrap_or(i64::MAX)
}
