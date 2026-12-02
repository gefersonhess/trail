//! One client session: JSON-RPC messages in, answers out.
//!
//! Lines are read in order. `initialize` is answered before the next line is
//! read, so nothing can overtake it; every other request runs in its own task.
//! A single writer task owns the output, so answers never interleave.

use serde_json::Value;
use tokio::io::{AsyncBufReadExt, AsyncRead, AsyncWrite, AsyncWriteExt, BufReader};
use tokio::sync::mpsc;
use tokio::task::JoinSet;
use trail_protocol::jsonrpc::{ErrorCode, ErrorObject, Id, Response, VERSION};
use trail_protocol::lifecycle::{
    INITIALIZE, InitializeParams, InitializeResult, PROTOCOL_VERSION, Peer, SHUTDOWN,
};

/// Serves one session until `input` ends, then waits for running requests and
/// writes their answers before returning.
pub async fn serve<R, W>(input: R, output: W) -> std::io::Result<()>
where
    R: AsyncRead + Unpin,
    W: AsyncWrite + Unpin + Send + 'static,
{
    let (outbox, inbox) = mpsc::unbounded_channel();
    let writer = tokio::spawn(write_all(inbox, output));
    let mut state = State::Starting;
    let mut requests = JoinSet::new();

    let mut lines = BufReader::new(input).lines();
    while let Some(line) = lines.next_line().await? {
        if line.trim().is_empty() {
            continue;
        }
        match read(&mut state, &line) {
            Step::Answer(response) => send(&outbox, &response),
            Step::Run { id, method, params } => {
                let outbox = outbox.clone();
                requests.spawn(async move {
                    let response = match guard(async move { dispatch(&method, &params) }).await {
                        Ok(result) => Response::result(id, result),
                        Err(error) => Response::error(Some(id), error),
                    };
                    send(&outbox, &response);
                });
            }
            Step::Ignore => {}
        }
        while requests.try_join_next().is_some() {}
    }

    while requests.join_next().await.is_some() {}
    drop(outbox);
    writer.await.map_err(std::io::Error::other)?
}

enum State {
    Starting,
    Initialized,
}

enum Step {
    Answer(Response),
    Run {
        id: Id,
        method: String,
        params: Value,
    },
    Ignore,
}

fn read(state: &mut State, line: &str) -> Step {
    let message: Value = match serde_json::from_str(line) {
        Ok(message) => message,
        Err(error) => {
            tracing::warn!(%error, "message.unparsable");
            return Step::Answer(Response::error(
                None,
                ErrorObject::new(ErrorCode::ParseError, format!("not JSON: {error}")),
            ));
        }
    };
    let (id, method, params) = match envelope(message) {
        Ok(parts) => parts,
        Err(response) => return Step::Answer(response),
    };
    let Some(id) = id else {
        tracing::debug!(method, "notification.ignored");
        return Step::Ignore;
    };

    match state {
        State::Starting if method == INITIALIZE => match initialize(params) {
            Ok(result) => {
                *state = State::Initialized;
                Step::Answer(Response::result(id, result))
            }
            Err(error) => Step::Answer(Response::error(Some(id), error)),
        },
        State::Starting => Step::Answer(Response::error(
            Some(id),
            ErrorObject::new(
                ErrorCode::NotInitialized,
                format!("{method} sent before initialize"),
            ),
        )),
        State::Initialized if method == INITIALIZE => Step::Answer(Response::error(
            Some(id),
            ErrorObject::new(ErrorCode::InvalidRequest, "already initialized"),
        )),
        State::Initialized => Step::Run { id, method, params },
    }
}

/// Splits a JSON-RPC message into its id, method and params, or answers why it
/// isn't a valid request.
fn envelope(message: Value) -> Result<(Option<Id>, String, Value), Response> {
    let Value::Object(mut fields) = message else {
        return Err(invalid(None, "a message must be a JSON object"));
    };
    let id = match fields.remove("id") {
        None | Some(Value::Null) => None,
        Some(value) => match serde_json::from_value(value) {
            Ok(id) => Some(id),
            Err(_) => return Err(invalid(None, "id must be a number or a string")),
        },
    };
    if fields.get("jsonrpc").and_then(Value::as_str) != Some(VERSION) {
        return Err(invalid(id, "jsonrpc must be \"2.0\""));
    }
    let Some(Value::String(method)) = fields.remove("method") else {
        return Err(invalid(id, "method must be a string"));
    };
    let params = fields.remove("params").unwrap_or(Value::Null);
    Ok((id, method, params))
}

fn invalid(id: Option<Id>, message: &str) -> Response {
    Response::error(id, ErrorObject::new(ErrorCode::InvalidRequest, message))
}

fn initialize(params: Value) -> Result<Value, ErrorObject> {
    let params: InitializeParams = serde_json::from_value(params)
        .map_err(|error| ErrorObject::new(ErrorCode::InvalidParams, error.to_string()))?;
    if params.protocol_version.major != PROTOCOL_VERSION.major {
        return Err(ErrorObject::new(
            ErrorCode::VersionMismatch,
            format!(
                "client speaks protocol {}, server speaks {PROTOCOL_VERSION}",
                params.protocol_version
            ),
        ));
    }
    tracing::info!(
        client = params.client.name,
        client_version = params.client.version,
        "session.initialized"
    );
    to_value(&InitializeResult {
        protocol_version: PROTOCOL_VERSION,
        server: Peer {
            name: "trail-server".to_owned(),
            version: env!("CARGO_PKG_VERSION").to_owned(),
        },
        languages: Vec::new(),
    })
}

fn dispatch(method: &str, _params: &Value) -> Result<Value, ErrorObject> {
    match method {
        SHUTDOWN => Ok(Value::Null),
        _ => Err(ErrorObject::new(
            ErrorCode::MethodNotFound,
            format!("unknown method {method}"),
        )),
    }
}

/// Runs `work` in its own task, so a panic inside it, from a dependency, fails
/// this request with an internal error instead of the whole server.
async fn guard<F>(work: F) -> Result<Value, ErrorObject>
where
    F: Future<Output = Result<Value, ErrorObject>> + Send + 'static,
{
    match tokio::spawn(work).await {
        Ok(outcome) => outcome,
        Err(error) => {
            tracing::error!(%error, "request.crashed");
            Err(ErrorObject::new(
                ErrorCode::InternalError,
                "the server failed while handling this request",
            ))
        }
    }
}

fn to_value(result: &impl serde::Serialize) -> Result<Value, ErrorObject> {
    serde_json::to_value(result)
        .map_err(|error| ErrorObject::new(ErrorCode::InternalError, error.to_string()))
}

fn send(outbox: &mpsc::UnboundedSender<String>, response: &Response) {
    match serde_json::to_string(response) {
        Ok(line) => {
            if outbox.send(line).is_err() {
                tracing::error!("output.closed");
            }
        }
        Err(error) => tracing::error!(%error, "response.unserializable"),
    }
}

async fn write_all<W>(
    mut inbox: mpsc::UnboundedReceiver<String>,
    mut output: W,
) -> std::io::Result<()>
where
    W: AsyncWrite + Unpin,
{
    while let Some(line) = inbox.recv().await {
        output.write_all(line.as_bytes()).await?;
        output.write_all(b"\n").await?;
        output.flush().await?;
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn a_panic_inside_a_request_becomes_an_internal_error() {
        let outcome = guard(async { panic!("dependency bug") }).await;
        assert_eq!(outcome.unwrap_err().code, ErrorCode::InternalError.code());
    }
}
