package main_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var binary string

func TestMain(m *testing.M) {
	os.Exit(buildAndRun(m))
}

func buildAndRun(m *testing.M) int {
	dir, err := os.MkdirTemp("", "trail-test")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}()

	binary = filepath.Join(dir, "trail")
	build := exec.Command("go", "build", "-race", "-o", binary, ".")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		return 1
	}
	return m.Run()
}

// The cases that end before the app takes over the terminal.
func TestArguments(t *testing.T) {
	t.Parallel()
	badConfig, err := filepath.Abs("testdata/badconfig")
	require.NoError(t, err)
	tests := []struct {
		name       string
		args       []string
		env        []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "help", args: []string{"--help"}, wantCode: 0, wantStdout: "usage: trail [base..head | #number"},
		{name: "short help", args: []string{"-h"}, wantCode: 0, wantStdout: "usage: trail [base..head | #number"},
		{name: "one revision", args: []string{"main"}, wantCode: 2, wantStderr: "want base..head"},
		{name: "no head", args: []string{"main.."}, wantCode: 2, wantStderr: "want base..head"},
		{name: "three dots", args: []string{"main...feature"}, wantCode: 2, wantStderr: "want base..head"},
		{name: "two reviews", args: []string{"a..b", "c..d"}, wantCode: 2, wantStderr: "one review at a time"},
		{name: "unknown theme", env: []string{"TRAIL_THEME=dracula"}, wantCode: 2, wantStderr: `unknown theme "dracula"`},
		{name: "unknown log level", env: []string{"TRAIL_LOG=loud"}, wantCode: 1, wantStderr: "TRAIL_LOG must be"},
		{name: "watch without a command", args: []string{"watch"}, wantCode: 2, wantStderr: "usage: trail watch"},
		{name: "watch status before any poll", args: []string{"watch", "status"}, wantCode: 0, wantStdout: "no host polled yet"},
		{name: "watch poll with no hosts", args: []string{"watch", "poll"}, wantCode: 0, wantStdout: "waiting"},
		{name: "watch install", args: []string{"watch", "install"}, env: []string{"HOME=" + t.TempDir()}, wantCode: 0, wantStdout: "start it with"},
		{name: "a pull request outside a clone", args: []string{"#12"}, wantCode: 1, wantStderr: "reading the origin remote"},
		{name: "a bad config", env: []string{"XDG_CONFIG_HOME=" + badConfig}, wantCode: 2, wantStderr: "unknown key colour"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(binary, tt.args...)
			cmd.Env = append(os.Environ(), append([]string{"XDG_STATE_HOME=" + t.TempDir(), "XDG_CONFIG_HOME=" + t.TempDir()}, tt.env...)...)
			cmd.Dir = t.TempDir()
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr

			err := cmd.Run()

			code := 0
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				code = exit.ExitCode()
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantCode, code, "stderr: %s", stderr.String())
			assert.Contains(t, stdout.String(), tt.wantStdout)
			assert.Contains(t, stderr.String(), tt.wantStderr)
		})
	}
}
