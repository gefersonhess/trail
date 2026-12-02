//! The JSON-RPC messages between the trail server and its clients.
//!
//! Every request, answer, notification and error code clients rely on is
//! defined here, and nowhere else. `docs/protocol.md` describes the same
//! contract in prose; the two must agree.

pub mod jsonrpc;
pub mod lifecycle;
