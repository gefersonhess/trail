//! Starting and ending a session: `initialize` and `shutdown`.

use std::fmt;
use std::str::FromStr;

use serde::{Deserialize, Deserializer, Serialize, Serializer};

/// The name of the first request of every session.
pub const INITIALIZE: &str = "initialize";

/// The name of the request that ends a session's work.
pub const SHUTDOWN: &str = "shutdown";

/// The protocol version this crate describes.
pub const PROTOCOL_VERSION: ProtocolVersion = ProtocolVersion { major: 1, minor: 0 };

/// A protocol version, written `MAJOR.MINOR` on the wire.
///
/// A minor version only adds things, so a client and server agree as long as
/// their major versions match.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct ProtocolVersion {
    /// Changes when the protocol breaks.
    pub major: u32,
    /// Changes when the protocol only adds.
    pub minor: u32,
}

impl fmt::Display for ProtocolVersion {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}.{}", self.major, self.minor)
    }
}

/// A version string that isn't `MAJOR.MINOR` with two whole numbers.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("protocol version {0:?} is not MAJOR.MINOR")]
pub struct InvalidVersion(String);

impl FromStr for ProtocolVersion {
    type Err = InvalidVersion;

    fn from_str(text: &str) -> Result<Self, Self::Err> {
        let invalid = || InvalidVersion(text.to_owned());
        let (major, minor) = text.split_once('.').ok_or_else(invalid)?;
        Ok(Self {
            major: major.parse().map_err(|_| invalid())?,
            minor: minor.parse().map_err(|_| invalid())?,
        })
    }
}

impl Serialize for ProtocolVersion {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        serializer.collect_str(self)
    }
}

impl<'de> Deserialize<'de> for ProtocolVersion {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let text = String::deserialize(deserializer)?;
        text.parse().map_err(serde::de::Error::custom)
    }
}

/// A client or server naming itself.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Peer {
    /// The program's name.
    pub name: String,
    /// The program's version.
    pub version: String,
}

/// The params of `initialize`.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct InitializeParams {
    /// The protocol version the client speaks.
    pub protocol_version: ProtocolVersion,
    /// The client.
    pub client: Peer,
}

/// The result of `initialize`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct InitializeResult {
    /// The protocol version the server speaks.
    pub protocol_version: ProtocolVersion,
    /// The server.
    pub server: Peer,
    /// The languages this build supports.
    pub languages: Vec<Language>,
}

/// A language this build of the server supports.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Language {
    /// The language's id, such as `go`.
    pub id: String,
    /// Whether its language server can be used.
    pub language_server: LanguageServerState,
}

/// Whether a language's server can be used.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(tag = "state", rename_all = "lowercase")]
pub enum LanguageServerState {
    /// Installed and starts.
    Ready,
    /// Not installed.
    Missing,
    /// Installed but fails to start.
    Failed {
        /// Why it failed.
        message: String,
    },
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn versions_read_and_write_as_major_dot_minor() {
        let version: ProtocolVersion = "1.7".parse().unwrap();
        assert_eq!(version, ProtocolVersion { major: 1, minor: 7 });
        assert_eq!(version.to_string(), "1.7");
    }

    #[test]
    fn versions_that_are_not_two_numbers_are_rejected() {
        for text in ["1", "1.", ".1", "1.x", "v1.0", "1.0.0", ""] {
            assert!(text.parse::<ProtocolVersion>().is_err(), "{text:?}");
        }
    }
}
