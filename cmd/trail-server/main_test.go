package main_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var binary string

func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == slowServer {
		serveSlowly()
		return
	}
	os.Exit(buildAndRun(m))
}

func buildAndRun(m *testing.M) int {
	dir, err := os.MkdirTemp("", "trail-server-test")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}()

	binary = filepath.Join(dir, "trail-server")
	build := exec.Command("go", "build", "-race", "-o", binary, ".")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		return 1
	}
	return m.Run()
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

func command(env ...string) *exec.Cmd {
	server := exec.Command(binary)
	server.Env = append(os.Environ(), append([]string{"GORACE=atexit_sleep_ms=0"}, env...)...)
	return server
}

// exchange sends lines to a fresh server, closes its stdin, and returns every
// line it wrote to stdout, each parsed strictly as an answer.
func exchange(t *testing.T, lines ...string) []answer {
	t.Helper()
	server := command()
	server.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	var stdout bytes.Buffer
	server.Stdout = &stdout
	require.NoError(t, server.Run())

	var answers []answer
	scanner := bufio.NewScanner(&stdout)
	for scanner.Scan() {
		answers = append(answers, parse(t, scanner.Bytes()))
	}
	return answers
}

func parse(t *testing.T, line []byte) answer {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(line))
	decoder.DisallowUnknownFields()
	var a answer
	require.NoError(t, decoder.Decode(&a), "stdout line is not an answer: %s", line)
	return a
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
	require.FailNow(t, "no answer", "id %s in %+v", id, answers)
	return answer{}
}

func TestInitialize_ReportsTheProtocolAndServer(t *testing.T) {
	t.Parallel()

	answers := exchange(t, initialize(1, "1.0"))

	require.Len(t, answers, 1)
	var result struct {
		ProtocolVersion string            `json:"protocolVersion"`
		Server          map[string]string `json:"server"`
		Languages       []struct {
			ID             string `json:"id"`
			LanguageServer struct {
				State string `json:"state"`
			} `json:"languageServer"`
		} `json:"languages"`
	}
	require.NoError(t, json.Unmarshal(find(t, answers, "1").Result, &result))
	assert.Equal(t, "1.0", result.ProtocolVersion)
	assert.Equal(t, "trail-server", result.Server["name"])
	require.Len(t, result.Languages, 3)
	assert.Equal(t, "go", result.Languages[0].ID)
	assert.Equal(t, "rust", result.Languages[1].ID)
	assert.Equal(t, "java", result.Languages[2].ID)
	for _, lang := range result.Languages {
		assert.Contains(t, []string{"ready", "missing"}, lang.LanguageServer.State, lang.ID)
	}
}

func TestSession_Answers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		lines    []string
		id       string
		wantCode int
	}{
		{
			name:     "a request before initialize is refused",
			lines:    []string{request(1, "shutdown")},
			id:       "1",
			wantCode: -32002,
		},
		{
			name:  "initialize after a refused request succeeds",
			lines: []string{request(1, "shutdown"), initialize(2, "1.0")},
			id:    "2",
		},
		{
			name:     "a different major version is refused",
			lines:    []string{initialize(1, "2.0")},
			id:       "1",
			wantCode: 1005,
		},
		{
			name:  "initialize can be retried after a version mismatch",
			lines: []string{initialize(1, "2.0"), initialize(2, "1.0")},
			id:    "2",
		},
		{
			name:  "a newer minor version is accepted",
			lines: []string{initialize(1, "1.9")},
			id:    "1",
		},
		{
			name:     "an unreadable version is invalid params",
			lines:    []string{initialize(1, "one")},
			id:       "1",
			wantCode: -32602,
		},
		{
			name:     "missing client is invalid params",
			lines:    []string{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"1.0"}}`},
			id:       "1",
			wantCode: -32602,
		},
		{
			name:     "missing params is invalid params",
			lines:    []string{`{"jsonrpc":"2.0","id":1,"method":"initialize"}`},
			id:       "1",
			wantCode: -32602,
		},
		{
			name:     "a second initialize is an invalid request",
			lines:    []string{initialize(1, "1.0"), initialize(2, "1.0")},
			id:       "2",
			wantCode: -32600,
		},
		{
			name:     "an unknown method is not found",
			lines:    []string{initialize(1, "1.0"), request(2, "review/nope")},
			id:       "2",
			wantCode: -32601,
		},
		{
			name:  "string ids come back unchanged",
			lines: []string{strings.Replace(initialize(0, "1.0"), `"id":0`, `"id":"first"`, 1)},
			id:    `"first"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := find(t, exchange(t, tt.lines...), tt.id)

			if tt.wantCode == 0 {
				assert.Nil(t, got.Error)
				return
			}
			require.NotNil(t, got.Error)
			assert.Equal(t, tt.wantCode, got.Error.Code)
		})
	}
}

func TestShutdown_AnswersNull(t *testing.T) {
	t.Parallel()

	got := find(t, exchange(t, initialize(1, "1.0"), request(2, "shutdown")), "2")

	assert.Nil(t, got.Error)
	assert.JSONEq(t, "null", string(got.Result))
}

func TestNotifications_GetNoAnswer(t *testing.T) {
	t.Parallel()

	answers := exchange(t, initialize(1, "1.0"), `{"jsonrpc":"2.0","method":"$/cancelRequest","params":{"id":9}}`)

	assert.Len(t, answers, 1)
}

func TestMalformedMessages_AreAnsweredWithTheIDWhenItCanBeRead(t *testing.T) {
	t.Parallel()

	answers := exchange(t,
		`{not json`,
		`[1,2]`,
		`{"jsonrpc":"1.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":2}`,
		`{"jsonrpc":"2.0","id":true,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":1.5,"method":"initialize"}`,
	)

	type got struct {
		ID   string
		Code int
	}
	var all []got
	for _, a := range answers {
		require.NotNil(t, a.Error)
		all = append(all, got{ID: string(a.ID), Code: a.Error.Code})
	}
	assert.Equal(t, []got{
		{ID: "null", Code: -32700},
		{ID: "null", Code: -32600},
		{ID: "1", Code: -32600},
		{ID: "2", Code: -32600},
		{ID: "null", Code: -32600},
		{ID: "null", Code: -32600},
	}, all)
}

func TestEveryRequest_GetsExactlyOneAnswer(t *testing.T) {
	t.Parallel()
	lines := []string{initialize(0, "1.0")}
	for id := 1; id <= 200; id++ {
		lines = append(lines, request(id, "shutdown"))
	}

	answers := exchange(t, lines...)

	require.Len(t, answers, 201)
	seen := map[string]bool{}
	for _, a := range answers {
		assert.Equal(t, "2.0", a.JSONRPC)
		assert.NotEqual(t, a.Result == nil, a.Error == nil, "exactly one of result and error")
		assert.False(t, seen[string(a.ID)], "id %s answered twice", a.ID)
		seen[string(a.ID)] = true
	}
}

func TestInvalidLogLevel_ExitsBeforeServing(t *testing.T) {
	t.Parallel()
	server := command("TRAIL_LOG=loud")
	var stderr bytes.Buffer
	server.Stderr = &stderr

	err := server.Run()

	var exit *exec.ExitError
	require.ErrorAs(t, err, &exit)
	assert.Equal(t, 2, exit.ExitCode())
	assert.Contains(t, stderr.String(), "TRAIL_LOG must be debug, info, warn or error")
}

func TestSIGTERM_StopsTheServerCleanly(t *testing.T) {
	t.Parallel()
	server := command()
	stdin, err := server.StdinPipe()
	require.NoError(t, err)
	stdout, err := server.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, server.Start())
	t.Cleanup(func() { _ = stdin.Close() })

	_, err = io.WriteString(stdin, initialize(1, "1.0")+"\n")
	require.NoError(t, err)
	line, err := bufio.NewReader(stdout).ReadBytes('\n')
	require.NoError(t, err)
	assert.Nil(t, parse(t, line).Error)
	require.NoError(t, server.Process.Signal(syscall.SIGTERM))

	exited := make(chan error, 1)
	go func() { exited <- server.Wait() }()
	select {
	case err := <-exited:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		_ = server.Process.Kill()
		require.FailNow(t, "server did not stop within 5s of SIGTERM")
	}
}
