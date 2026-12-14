//go:build integration

package main_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A pull request is found through the repository's origin, and GitHub is
// asked with gh's token for that host. The fake gh refuses, so the run ends
// before the app starts, with gh's reason.
func TestPullRequestArguments(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	gitIn(t, repo, "remote", "add", "origin", "git@github.acme.internal:accounts/api.git")
	bin := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\necho \"not logged in to $4\" >&2\nexit 1\n"), 0o700))
	tests := []struct {
		name string
		arg  string
		want string
	}{
		{name: "a number names origin's pull request", arg: "#12", want: "not logged in to github.acme.internal"},
		{name: "a bare number too", arg: "12", want: "not logged in to github.acme.internal"},
		{name: "a URL of origin's repository", arg: "https://github.acme.internal/accounts/api/pull/12", want: "not logged in to github.acme.internal"},
		{name: "a URL of another repository", arg: "https://github.com/someone/else/pull/3", want: "run trail in a clone of it"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(binary, tt.arg)
			cmd.Dir = repo
			cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"XDG_STATE_HOME="+t.TempDir(), "XDG_CONFIG_HOME="+t.TempDir())
			var stderr bytes.Buffer
			cmd.Stderr = &stderr

			err := cmd.Run()

			var exit *exec.ExitError
			require.True(t, errors.As(err, &exit), "%v: %s", err, stderr.String())
			assert.Equal(t, 1, exit.ExitCode())
			assert.Contains(t, stderr.String(), tt.want)
		})
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
}
