package main_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "trail-server-test")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	binary = filepath.Join(dir, "trail-server")
	build := exec.Command("go", "build", "-race", "-o", binary, ".")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		os.Exit(1)
	}
	code := m.Run()
	if err := os.RemoveAll(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	os.Exit(code)
}

type answer struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// exchange sends lines to a fresh server, closes its stdin, and returns every
// line it wrote to stdout, each parsed as an answer.
func exchange(t *testing.T, lines ...string) []answer {
	t.Helper()
	server := exec.Command(binary)
	server.Env = append(os.Environ(), "GORACE=atexit_sleep_ms=0")
	server.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	var stdout bytes.Buffer
	server.Stdout = &stdout
	if err := server.Run(); err != nil {
		t.Fatalf("server exited with %v", err)
	}

	var answers []answer
	scanner := bufio.NewScanner(&stdout)
	for scanner.Scan() {
		decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
		decoder.DisallowUnknownFields()
		var a answer
		if err := decoder.Decode(&a); err != nil {
			t.Fatalf("stdout line is not an answer: %s: %v", scanner.Text(), err)
		}
		answers = append(answers, a)
	}
	return answers
}

func initialize(id int, version string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"initialize","params":{"protocolVersion":%q,"client":{"name":"test","version":"0"}}}`, id, version)
}

func request(id int, method string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q}`, id, method)
}

func find(t *testing.T, answers []answer, id string) answer {
	t.Helper()
	for _, a := range answers {
		if string(a.ID) == id {
			return a
		}
	}
	t.Fatalf("no answer to %s in %+v", id, answers)
	return answer{}
}

func errorCode(t *testing.T, a answer) int {
	t.Helper()
	if a.Error == nil {
		t.Fatalf("answer %s is not an error: %s", a.ID, a.Result)
	}
	return a.Error.Code
}

func TestInitializeReportsTheProtocolAndServer(t *testing.T) {
	answers := exchange(t, initialize(1, "1.0"))

	if len(answers) != 1 {
		t.Fatalf("got %d answers", len(answers))
	}
	var result struct {
		ProtocolVersion string            `json:"protocolVersion"`
		Server          map[string]string `json:"server"`
		Languages       []any             `json:"languages"`
	}
	if err := json.Unmarshal(find(t, answers, "1").Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.ProtocolVersion != "1.0" || result.Server["name"] != "trail-server" || result.Languages == nil || len(result.Languages) != 0 {
		t.Fatalf("got %+v", result)
	}
}

func TestRequestsBeforeInitializeAreRefused(t *testing.T) {
	answers := exchange(t, request(1, "shutdown"), initialize(2, "1.0"))

	if code := errorCode(t, find(t, answers, "1")); code != -32002 {
		t.Fatalf("got %d", code)
	}
	if find(t, answers, "2").Error != nil {
		t.Fatal("initialize after a refused request failed")
	}
}

func TestADifferentMajorVersionIsRefusedAndInitializeCanBeRetried(t *testing.T) {
	answers := exchange(t, initialize(1, "2.0"), initialize(2, "1.0"))

	if code := errorCode(t, find(t, answers, "1")); code != 1005 {
		t.Fatalf("got %d", code)
	}
	if find(t, answers, "2").Error != nil {
		t.Fatal("retried initialize failed")
	}
}

func TestANewerMinorVersionIsAccepted(t *testing.T) {
	answers := exchange(t, initialize(1, "1.9"))

	if find(t, answers, "1").Error != nil {
		t.Fatal("1.9 was refused")
	}
}

func TestMalformedInitializeParamsAreInvalidParams(t *testing.T) {
	answers := exchange(t,
		initialize(1, "one"),
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"1.0"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"initialize"}`,
	)

	for _, id := range []string{"1", "2", "3"} {
		if code := errorCode(t, find(t, answers, id)); code != -32602 {
			t.Fatalf("answer %s: got %d", id, code)
		}
	}
}

func TestASecondInitializeIsAnInvalidRequest(t *testing.T) {
	answers := exchange(t, initialize(1, "1.0"), initialize(2, "1.0"))

	if code := errorCode(t, find(t, answers, "2")); code != -32600 {
		t.Fatalf("got %d", code)
	}
}

func TestShutdownAnswersNullAndUnknownMethodsAreNotFound(t *testing.T) {
	answers := exchange(t, initialize(1, "1.0"), request(2, "shutdown"), request(3, "review/nope"))

	if shutdown := find(t, answers, "2"); shutdown.Error != nil || string(shutdown.Result) != "null" {
		t.Fatalf("shutdown answered %+v", shutdown)
	}
	if code := errorCode(t, find(t, answers, "3")); code != -32601 {
		t.Fatalf("got %d", code)
	}
}

func TestStringIDsComeBackUnchanged(t *testing.T) {
	answers := exchange(t, `{"jsonrpc":"2.0","id":"first","method":"initialize","params":{"protocolVersion":"1.0","client":{"name":"t","version":"0"}}}`)

	if string(answers[0].ID) != `"first"` {
		t.Fatalf("got id %s", answers[0].ID)
	}
}

func TestNotificationsGetNoAnswer(t *testing.T) {
	answers := exchange(t, initialize(1, "1.0"), `{"jsonrpc":"2.0","method":"$/cancelRequest","params":{"id":9}}`)

	if len(answers) != 1 {
		t.Fatalf("got %d answers", len(answers))
	}
}

func TestLinesThatAreNotJSONAreParseErrorsWithANullID(t *testing.T) {
	answers := exchange(t, "{not json")

	if code := errorCode(t, answers[0]); code != -32700 || string(answers[0].ID) != "null" {
		t.Fatalf("got %d with id %s", code, answers[0].ID)
	}
}

func TestJSONThatIsNotARequestIsAnInvalidRequest(t *testing.T) {
	answers := exchange(t,
		`[1,2]`,
		`{"jsonrpc":"1.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":2}`,
		`{"jsonrpc":"2.0","id":true,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":1.5,"method":"initialize"}`,
	)

	var ids []string
	for _, a := range answers {
		if code := errorCode(t, a); code != -32600 {
			t.Fatalf("answer %s: got %d", a.ID, code)
		}
		ids = append(ids, string(a.ID))
	}
	if got := strings.Join(ids, " "); got != "null 1 2 null null" {
		t.Fatalf("got ids %s", got)
	}
}

func TestEveryRequestGetsExactlyOneAnswer(t *testing.T) {
	lines := []string{initialize(0, "1.0")}
	for id := 1; id <= 200; id++ {
		lines = append(lines, request(id, "shutdown"))
	}

	answers := exchange(t, lines...)

	if len(answers) != 201 {
		t.Fatalf("got %d answers", len(answers))
	}
	seen := map[string]bool{}
	for _, a := range answers {
		if a.JSONRPC != "2.0" || (a.Result == nil) == (a.Error == nil) || seen[string(a.ID)] {
			t.Fatalf("bad answer %+v", a)
		}
		seen[string(a.ID)] = true
	}
}
