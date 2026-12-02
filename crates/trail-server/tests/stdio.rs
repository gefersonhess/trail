//! The server binary driven over stdio, as a client would.

#![cfg(test)]

use std::io::Write;
use std::process::{Command, Stdio};

use serde_json::{Value, json};

/// Sends `lines` to a fresh server, closes stdin, and returns every line it
/// wrote to stdout, parsed, with its exit status.
fn exchange(lines: &[Value]) -> (Vec<Value>, std::process::ExitStatus) {
    exchange_raw(&lines.iter().map(Value::to_string).collect::<Vec<_>>())
}

fn exchange_raw(lines: &[String]) -> (Vec<Value>, std::process::ExitStatus) {
    let mut server = Command::new(env!("CARGO_BIN_EXE_trail-server"))
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .spawn()
        .unwrap();
    let mut stdin = server.stdin.take().unwrap();
    for line in lines {
        writeln!(stdin, "{line}").unwrap();
    }
    drop(stdin);
    let output = server.wait_with_output().unwrap();
    let stdout = String::from_utf8(output.stdout).unwrap();
    let answers = stdout
        .lines()
        .map(|line| serde_json::from_str(line).unwrap_or_else(|_| panic!("not JSON: {line}")))
        .collect();
    (answers, output.status)
}

fn initialize(id: i64) -> Value {
    json!({
        "jsonrpc": "2.0",
        "id": id,
        "method": "initialize",
        "params": {
            "protocolVersion": "1.0",
            "client": {"name": "test", "version": "0"}
        }
    })
}

fn request(id: i64, method: &str) -> Value {
    json!({"jsonrpc": "2.0", "id": id, "method": method})
}

fn answer(answers: &[Value], id: i64) -> &Value {
    answers
        .iter()
        .find(|answer| answer["id"] == id)
        .unwrap_or_else(|| panic!("no answer to {id} in {answers:?}"))
}

#[test]
fn initialize_reports_the_protocol_and_server() {
    let (answers, status) = exchange(&[initialize(1)]);

    assert!(status.success());
    assert_eq!(answers.len(), 1);
    let result = &answer(&answers, 1)["result"];
    assert_eq!(result["protocolVersion"], "1.0");
    assert_eq!(result["server"]["name"], "trail-server");
    assert_eq!(result["languages"], json!([]));
}

#[test]
fn requests_before_initialize_are_refused() {
    let (answers, _) = exchange(&[request(1, "shutdown"), initialize(2)]);

    assert_eq!(answer(&answers, 1)["error"]["code"], -32002);
    assert!(answer(&answers, 2)["result"].is_object());
}

#[test]
fn a_different_major_version_is_refused() {
    let mut init = initialize(1);
    init["params"]["protocolVersion"] = json!("2.0");
    let (answers, _) = exchange(&[init, initialize(2)]);

    assert_eq!(answer(&answers, 1)["error"]["code"], 1005);
    assert!(answer(&answers, 2)["result"].is_object());
}

#[test]
fn a_newer_minor_version_is_accepted() {
    let mut init = initialize(1);
    init["params"]["protocolVersion"] = json!("1.9");
    let (answers, _) = exchange(&[init]);

    assert!(answer(&answers, 1)["result"].is_object());
}

#[test]
fn malformed_initialize_params_are_invalid_params() {
    let mut init = initialize(1);
    init["params"] = json!({"protocolVersion": "one"});
    let (answers, _) = exchange(&[init]);

    assert_eq!(answer(&answers, 1)["error"]["code"], -32602);
}

#[test]
fn a_second_initialize_is_an_invalid_request() {
    let (answers, _) = exchange(&[initialize(1), initialize(2)]);

    assert_eq!(answer(&answers, 2)["error"]["code"], -32600);
}

#[test]
fn shutdown_answers_null_and_unknown_methods_are_not_found() {
    let (answers, _) = exchange(&[
        initialize(1),
        request(2, "shutdown"),
        request(3, "review/nope"),
    ]);

    assert_eq!(answer(&answers, 2)["result"], Value::Null);
    assert_eq!(answer(&answers, 3)["error"]["code"], -32601);
}

#[test]
fn string_ids_come_back_unchanged() {
    let mut init = initialize(0);
    init["id"] = json!("first");
    let (answers, _) = exchange(&[init]);

    assert_eq!(answers[0]["id"], "first");
}

#[test]
fn notifications_get_no_answer() {
    let (answers, _) = exchange(&[
        initialize(1),
        json!({"jsonrpc": "2.0", "method": "$/cancelRequest", "params": {"id": 9}}),
    ]);

    assert_eq!(answers.len(), 1);
}

#[test]
fn lines_that_are_not_json_are_parse_errors_with_a_null_id() {
    let (answers, status) = exchange_raw(&["{not json".to_owned()]);

    assert!(status.success());
    assert_eq!(answers[0]["error"]["code"], -32700);
    assert_eq!(answers[0]["id"], Value::Null);
}

#[test]
fn json_that_is_not_a_request_is_an_invalid_request() {
    let (answers, _) = exchange(&[
        json!([1, 2]),
        json!({"jsonrpc": "1.0", "id": 1, "method": "initialize"}),
        json!({"jsonrpc": "2.0", "id": 2}),
        json!({"jsonrpc": "2.0", "id": true, "method": "initialize"}),
    ]);

    assert_eq!(answers.len(), 4);
    for answer in &answers {
        assert_eq!(answer["error"]["code"], -32600, "{answer}");
    }
    let ids: Vec<&Value> = answers.iter().map(|answer| &answer["id"]).collect();
    assert_eq!(ids, [&Value::Null, &json!(1), &json!(2), &Value::Null]);
}

#[test]
fn every_answer_is_a_json_rpc_response() {
    let (answers, _) = exchange(&[initialize(1), request(2, "shutdown")]);

    for answer in answers {
        assert_eq!(answer["jsonrpc"], "2.0");
        assert_ne!(
            answer.get("result").is_some(),
            answer.get("error").is_some()
        );
    }
}
