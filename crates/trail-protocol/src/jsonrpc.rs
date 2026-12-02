//! JSON-RPC 2.0 envelopes and the error codes trail uses.

use serde::{Deserialize, Serialize};
use serde_json::Value;

/// The only JSON-RPC version trail speaks.
pub const VERSION: &str = "2.0";

/// A request id, which JSON-RPC allows to be a number or a string.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(untagged)]
pub enum Id {
    /// A numeric id.
    Number(i64),
    /// A string id.
    String(String),
}

/// The answer to a request: its result or its error.
#[derive(Debug, Serialize)]
pub struct Response {
    jsonrpc: &'static str,
    id: Option<Id>,
    #[serde(flatten)]
    outcome: Outcome,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "lowercase")]
enum Outcome {
    Result(Value),
    Error(ErrorObject),
}

impl Response {
    /// A successful answer to the request with `id`.
    #[must_use]
    pub fn result(id: Id, result: Value) -> Self {
        Self {
            jsonrpc: VERSION,
            id: Some(id),
            outcome: Outcome::Result(result),
        }
    }

    /// An error answer. `id` is `None` only when the request's id could not
    /// be read, as JSON-RPC requires for parse errors and invalid requests.
    #[must_use]
    pub fn error(id: Option<Id>, error: ErrorObject) -> Self {
        Self {
            jsonrpc: VERSION,
            id,
            outcome: Outcome::Error(error),
        }
    }
}

/// The `error` member of an error answer.
#[derive(Debug, Clone, PartialEq, Serialize)]
pub struct ErrorObject {
    /// The numeric code clients branch on.
    pub code: i64,
    /// A message a client can show to a person.
    pub message: String,
    /// Details for programs, when there are any.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub data: Option<Value>,
}

impl ErrorObject {
    /// An error with `code` and a message, and no details.
    #[must_use]
    pub fn new(code: ErrorCode, message: impl Into<String>) -> Self {
        Self {
            code: code.code(),
            message: message.into(),
            data: None,
        }
    }
}

/// Every error code in protocol v1.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ErrorCode {
    /// A message isn't JSON.
    ParseError,
    /// JSON, but not a JSON-RPC request.
    InvalidRequest,
    /// Unknown method.
    MethodNotFound,
    /// Params don't match the method.
    InvalidParams,
    /// A bug, including a panic caught in a dependency.
    InternalError,
    /// Any request before `initialize`.
    NotInitialized,
    /// The client cancelled the request.
    Cancelled,
    /// The path doesn't exist or isn't a git repository.
    RepoNotFound,
    /// A `repo` form this server can't handle, such as a URL.
    RepoKindUnsupported,
    /// `base` or `head` doesn't resolve.
    CommitNotFound,
    /// An unknown or closed review id.
    ReviewNotFound,
    /// A different major protocol version at `initialize`.
    VersionMismatch,
    /// The session already holds the maximum number of open reviews.
    TooManyReviews,
}

impl ErrorCode {
    /// The number sent on the wire.
    #[must_use]
    pub const fn code(self) -> i64 {
        match self {
            Self::ParseError => -32700,
            Self::InvalidRequest => -32600,
            Self::MethodNotFound => -32601,
            Self::InvalidParams => -32602,
            Self::InternalError => -32603,
            Self::NotInitialized => -32002,
            Self::Cancelled => -32800,
            Self::RepoNotFound => 1001,
            Self::RepoKindUnsupported => 1002,
            Self::CommitNotFound => 1003,
            Self::ReviewNotFound => 1004,
            Self::VersionMismatch => 1005,
            Self::TooManyReviews => 1006,
        }
    }
}
