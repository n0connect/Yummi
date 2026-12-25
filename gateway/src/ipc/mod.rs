//! IPC server — Unix domain socket for orchestrator communication.
//!
//! Security model:
//! - Read-only ops (Ping, CheckScope, GetStatus) are open to any local process.
//! - Write ops (AddTemporaryRule, RemoveRule) require the connecting process to
//!   match an allowlisted UID (Linux: SO_PEERCRED; macOS/other: bypassed).
//! - A shared Semaphore caps concurrent connections at MAX_CONNECTIONS.

mod handlers;
pub mod protocol;

use std::os::unix::fs::PermissionsExt;
use std::sync::Arc;
use std::time::Instant;

use tokio_util::bytes::Bytes;
use tokio_util::codec::{Framed, LengthDelimitedCodec};
use futures_util::{SinkExt, StreamExt};
use tokio::net::UnixListener;
use tokio::sync::Semaphore;

use self::handlers::{error_response, process_request};
use self::protocol::IpcRequest;
use crate::audit::AuditLog;
use crate::error::{Coded, ErrorCode, GatewayError, Result};
use crate::logging::{self, info};
use crate::network::NftablesController;
use crate::policy::PolicyEngine;

/// Maximum concurrent IPC connections. Prevents file-descriptor exhaustion.
const MAX_CONNECTIONS: usize = 32;

/// Largest request the gateway reads.
const MAX_MESSAGE_BYTES: usize = 1 << 20;

/// IPC server exposing policy queries to orchestrator.
pub struct IpcServer {
    socket_path: String,
    /// Unix file mode applied to the bound socket after creation (config
    /// `ipc.socket_mode`, default 0o600). Defense-in-depth for deployments
    /// where the socket path is reachable by more than gateway/orchestrator's
    /// own containers — SO_PEERCRED UID gating gates write ops regardless,
    /// but a wide-open socket file is still a wider surface than necessary.
    socket_mode: u32,
    policy: PolicyEngine,
    audit: AuditLog,
    /// UIDs allowed to perform write operations. Empty = allow any local UID.
    allowed_uids: Vec<u32>,
    /// Caps concurrent connections to prevent DoS.
    semaphore: Arc<Semaphore>,
    /// Live nftables controller — when present, AddTemporaryRule also updates kernel rules.
    ctrl: Option<Arc<NftablesController>>,
    /// Process start time, for GetStatus's uptime_secs.
    started_at: Instant,
}

impl IpcServer {
    pub fn new(cfg: &crate::config::IpcConfig, policy: PolicyEngine, audit: AuditLog) -> Self {
        // Default: allow root (0) and current process UID.
        let current_uid = {
            #[cfg(target_os = "linux")]
            {
                unsafe { libc_uid() }
            }
            #[cfg(not(target_os = "linux"))]
            {
                0u32
            }
        };
        let allowed_uids = if current_uid == 0 {
            vec![0u32]
        } else {
            vec![0u32, current_uid]
        };

        Self {
            socket_path: cfg.socket_path.clone(),
            socket_mode: cfg.socket_mode,
            policy,
            audit,
            allowed_uids,
            semaphore: Arc::new(Semaphore::new(MAX_CONNECTIONS)),
            ctrl: None,
            started_at: Instant::now(),
        }
    }

    /// Attach the live nftables controller so write ops also update kernel rules.
    pub fn with_controller(mut self, ctrl: Arc<NftablesController>) -> Self {
        self.ctrl = Some(ctrl);
        self
    }

    /// Run the IPC server loop.
    pub async fn run(self) {
        let listener = match self.bind() {
            Ok(listener) => listener,
            Err(err) => return logging::failure("bind_ipc_socket", &err),
        };
        info!(path = %self.socket_path, max_connections = MAX_CONNECTIONS, "IPC server listening");

        loop {
            // Take a slot before accepting: with MAX_CONNECTIONS active, new
            // connections wait. The semaphore is never closed.
            let Ok(permit) = self.semaphore.clone().acquire_owned().await else {
                break;
            };
            match listener.accept().await.coded(ErrorCode::ConnectionFailed) {
                Ok((stream, _addr)) => {
                    let connection = Connection {
                        policy: self.policy.clone(),
                        audit: self.audit.clone(),
                        allowed_uids: self.allowed_uids.clone(),
                        ctrl: self.ctrl.clone(),
                        started_at: self.started_at,
                    };
                    tokio::spawn(async move {
                        let _permit = permit; // released when the handler finishes
                        logging::if_failed("ipc_connection", connection.serve(stream).await);
                    });
                }
                Err(err) => logging::failure("ipc_accept", &err),
            }
        }
    }

    /// Bind the socket and give its file the configured mode. `bind` alone
    /// leaves the mode to the umask, which may be wider than `ipc.socket_mode`.
    fn bind(&self) -> Result<UnixListener> {
        match std::fs::remove_file(&self.socket_path) {
            Err(e) if e.kind() != std::io::ErrorKind::NotFound => {
                return Err(GatewayError::new(ErrorCode::SocketBind, e));
            }
            _ => {}
        }
        if let Some(parent) = std::path::Path::new(&self.socket_path).parent() {
            std::fs::create_dir_all(parent).coded(ErrorCode::SocketBind)?;
        }
        let listener = UnixListener::bind(&self.socket_path).coded(ErrorCode::SocketBind)?;
        logging::if_failed(
            "set_socket_mode",
            std::fs::set_permissions(
                &self.socket_path,
                std::fs::Permissions::from_mode(self.socket_mode),
            )
            .coded(ErrorCode::SocketPermission),
        );
        Ok(listener)
    }
}

/// One client and what its requests are answered from.
struct Connection {
    policy: PolicyEngine,
    audit: AuditLog,
    allowed_uids: Vec<u32>,
    ctrl: Option<Arc<NftablesController>>,
    started_at: Instant,
}

impl Connection {
    /// Protocol: 4-byte big-endian length prefix + JSON payload.
    async fn serve(self, stream: tokio::net::UnixStream) -> Result<()> {
        // Resolved once per connection (Linux only, via SO_PEERCRED).
        let peer_uid = peer_uid_from_stream(&stream);
        let codec = LengthDelimitedCodec::builder()
            .big_endian()
            .length_field_length(4)
            .max_frame_length(MAX_MESSAGE_BYTES)
            .new_codec();
        let mut framed = Framed::new(stream, codec);
        while let Some(frame) = framed.next().await {
            let buf = match frame {
                Ok(bytes) => bytes,
                Err(err) if err.kind() == std::io::ErrorKind::InvalidData => {
                    return Err(GatewayError::new(ErrorCode::MessageTooLarge, err));
                }
                Err(err) if err.kind() == std::io::ErrorKind::UnexpectedEof => {
                    return Ok(());
                }
                Err(err) => {
                    return Err(GatewayError::new(ErrorCode::ConnectionFailed, err));
                }
            };

            let request = serde_json::from_slice::<IpcRequest>(&buf);
            let response = match request.coded(ErrorCode::MessageInvalid) {
                Ok(request) => process_request(
                    request,
                    &self.policy,
                    peer_uid,
                    &self.allowed_uids,
                    self.ctrl.as_deref(),
                    &self.audit,
                    self.started_at,
                ),
                Err(err) => {
                    logging::failure("parse_ipc_request", &err);
                    error_response(err.code())
                }
            };

            let body = serde_json::to_vec(&response).coded(ErrorCode::ConnectionFailed)?;
            framed
                .send(Bytes::from(body))
                .await
                .coded(ErrorCode::ConnectionFailed)?;
        }
        Ok(())
    }
}

/// Extract the peer UID from a Unix stream via SO_PEERCRED (Linux only).
fn peer_uid_from_stream(stream: &tokio::net::UnixStream) -> Option<u32> {
    #[cfg(target_os = "linux")]
    {
        match stream.peer_cred().coded(ErrorCode::PeerUnknown) {
            Ok(cred) => Some(cred.uid()),
            Err(err) => {
                logging::failure("read_peer_credentials", &err);
                None // an unknown peer may not change anything
            }
        }
    }
    #[cfg(not(target_os = "linux"))]
    {
        let _ = stream;
        None // dev mode — skip auth
    }
}

#[cfg(target_os = "linux")]
unsafe fn libc_uid() -> u32 {
    libc::getuid()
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

    // TestSetTimeout-style regression: `ipc.socket_mode` was parsed from YAML
    // and unit-tested at the config layer, but IpcServer::run() never actually
    // applied it to the bound socket file — UnixListener::bind leaves the file
    // at whatever the process umask produces, not the configured mode. An
    // operator setting socket_mode: 0o600 (the documented default) got no
    // enforcement at all. This spawns a real IpcServer against a temp path and
    // asserts the file's actual mode matches what was configured.
    #[tokio::test(flavor = "multi_thread")]
    async fn test_run_applies_configured_socket_mode() {
        let _ = tracing_subscriber::fmt().with_test_writer().try_init();
        // Deliberately NOT std::env::temp_dir(): on macOS that resolves to a
        // long /var/folders/.../T path which, combined with a UUID filename,
        // exceeds a Unix domain socket's SUN_LEN limit (~104 bytes) — a
        // test-environment issue unrelated to the gateway code under test.
        // /tmp itself is short enough on every platform this test runs on.
        let socket_path = format!("/tmp/yummi-test-{}.sock", std::process::id());
        let _ = std::fs::remove_file(&socket_path);

        let ipc_cfg = crate::config::IpcConfig {
            socket_path: socket_path.clone(),
            socket_mode: 0o600,
        };
        let policy = make_policy();
        let audit = AuditLog::open(":memory:").expect("audit log");
        let server = IpcServer::new(&ipc_cfg, policy, audit);

        let handle = tokio::spawn(server.run());
        // Poll for the socket file to appear rather than a fixed sleep — bind
        // happens near-instantly, but this avoids a flaky race on a slow CI box.
        let deadline = std::time::Instant::now() + std::time::Duration::from_secs(2);
        while !std::path::Path::new(&socket_path).exists() {
            if std::time::Instant::now() > deadline {
                panic!("socket file never appeared at {socket_path}");
            }
            tokio::time::sleep(std::time::Duration::from_millis(10)).await;
        }

        let mode = std::fs::metadata(&socket_path)
            .expect("stat socket file")
            .permissions()
            .mode()
            & 0o777;
        assert_eq!(
            mode, 0o600,
            "socket file mode must match configured socket_mode, got {mode:o}"
        );

        handle.abort();
        let _ = std::fs::remove_file(&socket_path);
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn test_framed_ping_pong_and_rejects_oversized_frame() {
        use tokio::io::{AsyncReadExt, AsyncWriteExt};

        let socket_path = format!("/tmp/yummi-frame-{}.sock", std::process::id());
        let _ = std::fs::remove_file(&socket_path);
        let ipc_cfg = crate::config::IpcConfig {
            socket_path: socket_path.clone(),
            socket_mode: 0o600,
        };
        let server = IpcServer::new(&ipc_cfg, make_policy(), AuditLog::open(":memory:").unwrap());
        let handle = tokio::spawn(server.run());

        let deadline = std::time::Instant::now() + std::time::Duration::from_secs(2);
        while !std::path::Path::new(&socket_path).exists() {
            if std::time::Instant::now() > deadline {
                panic!("socket file never appeared");
            }
            tokio::time::sleep(std::time::Duration::from_millis(10)).await;
        }

        // Valid Ping -> Pong round-trip using raw 4-byte big-endian framing.
        let mut client = tokio::net::UnixStream::connect(&socket_path).await.unwrap();
        let req = br#"{"type":"ping"}"#;
        client.write_all(&(req.len() as u32).to_be_bytes()).await.unwrap();
        client.write_all(req).await.unwrap();
        let mut len_buf = [0u8; 4];
        client.read_exact(&mut len_buf).await.unwrap();
        let mut resp = vec![0u8; u32::from_be_bytes(len_buf) as usize];
        client.read_exact(&mut resp).await.unwrap();
        assert_eq!(std::str::from_utf8(&resp).unwrap(), r#"{"type":"pong"}"#);

        // Oversized frame must be rejected (server closes connection).
        let huge = (MAX_MESSAGE_BYTES as u32) + 1;
        client.write_all(&huge.to_be_bytes()).await.unwrap();
        let mut probe = [0u8; 1];
        let n = client.read(&mut probe).await.unwrap_or(0);
        assert_eq!(n, 0, "server must close connection on oversized frame");

        handle.abort();
        let _ = std::fs::remove_file(&socket_path);
    }
}
