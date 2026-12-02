//! Runs language servers for trail and asks them for calls.
//!
//! One generic client for every language server; a language supplies only its
//! spec through `trail-core`. Implements the call-finding port.
