//! Network controller — Linux/nftables only.
//!
//! gateway is designed exclusively for Linux (Docker). It manages nftables FORWARD
//! chain rules on the Docker bridge so that sandbox's outbound traffic is filtered
//! at the network level before reaching external targets.
//!
//! There is no cross-platform abstraction: this module compiles and runs only
//! on Linux. The trait layer has been removed — `NftablesController` is the
//! single concrete implementation.

mod mac;
pub mod nftables;
mod ruleset;

pub use nftables::NftablesController;
