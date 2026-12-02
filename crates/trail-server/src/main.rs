//! The trail server: serves trail-protocol over stdio and WebSocket.
//!
//! Wires the adapters into `trail-core`. Never panics on purpose and never
//! writes anything but protocol messages to stdout.

mod session;

use std::io::IsTerminal;
use std::process::ExitCode;

use tracing_subscriber::EnvFilter;

#[tokio::main]
async fn main() -> ExitCode {
    tracing_subscriber::fmt()
        .with_writer(std::io::stderr)
        .with_ansi(std::io::stderr().is_terminal())
        .with_env_filter(
            EnvFilter::try_from_env("TRAIL_LOG").unwrap_or_else(|_| EnvFilter::new("info")),
        )
        .init();

    tracing::info!(version = env!("CARGO_PKG_VERSION"), "server.started");
    match session::serve(tokio::io::stdin(), tokio::io::stdout()).await {
        Ok(()) => {
            tracing::info!("server.stopped");
            ExitCode::SUCCESS
        }
        Err(error) => {
            tracing::error!(%error, "server.failed");
            ExitCode::FAILURE
        }
    }
}
