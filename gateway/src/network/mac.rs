//! Masks the vendor part of the egress interface's MAC address.
//!
//! Best effort: a missing interface name, a missing capability or a busy device
//! means "less stealthy", never "less safe", so it does not stop the gateway.

use std::process::Command;

use crate::clock;
use crate::error::{Coded, ErrorCode, GatewayError, Result};
use crate::logging::info;

/// Assign a random locally-administered MAC to `interface`.
pub fn randomize(interface: &str) -> Result<()> {
    if interface.is_empty() {
        return Err(GatewayError::new(
            ErrorCode::MacRandomize,
            "mac_randomization is on but network.interface is empty",
        ));
    }
    let mac = format_mac(random_locally_administered_mac());
    let out = Command::new("ip")
        .args(["link", "set", interface, "address", &mac])
        .output()
        .coded(ErrorCode::MacRandomize)?;
    if !out.status.success() {
        return Err(GatewayError::new(
            ErrorCode::MacRandomize,
            String::from_utf8_lossy(&out.stderr),
        ));
    }
    info!(interface, mac, "egress MAC randomized");
    Ok(())
}

/// Setting bit 1 of the first octet marks the address locally administered;
/// clearing bit 0 marks it unicast.
fn random_locally_administered_mac() -> [u8; 6] {
    let mut mac = [0u8; 6];
    for b in mac.iter_mut() {
        *b = rand_byte();
    }
    mac[0] = (mac[0] | 0b0000_0010) & 0b1111_1110;
    mac
}

/// Clock jitter is enough here: this is a fingerprint mask, not a secret.
fn rand_byte() -> u8 {
    let nanos = clock::unix_nanos();
    (nanos ^ nanos.rotate_left(13)) as u8
}

fn format_mac(mac: [u8; 6]) -> String {
    mac.iter()
        .map(|b| format!("{b:02x}"))
        .collect::<Vec<_>>()
        .join(":")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_random_mac_is_locally_administered_and_unicast() {
        for _ in 0..20 {
            let mac = random_locally_administered_mac();
            assert_eq!(
                mac[0] & 0b0000_0010,
                0b0000_0010,
                "locally-administered bit must be set"
            );
            assert_eq!(mac[0] & 0b0000_0001, 0, "unicast bit must be clear");
        }
    }

    #[test]
    fn test_format_mac_produces_colon_separated_hex() {
        let formatted = format_mac([0x02, 0xAB, 0x00, 0x11, 0xFF, 0x9c]);
        assert_eq!(formatted, "02:ab:00:11:ff:9c");
    }
}
