//go:build integration

package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var walkEnded = regexp.MustCompile(`msg=walk\.(done|failed)`)

// A local range finds its repository's run_build through origin. The fake
// jdtls leaves a file behind when a review starts it, which one of a Gradle
// project does only where its build may run.
func TestRunBuild_LocalRange(t *testing.T) {
	t.Parallel()
	// A race build takes 8 seconds of CPU to start, and this starts five.
	trail := filepath.Join(t.TempDir(), "trail")
	out, err := exec.Command("go", "build", "-o", trail, ".").CombinedOutput()
	require.NoError(t, err, "%s", out)
	const host = "[[host]]\nname = \"github.acme.internal\"\n[[host.repo]]\nname = \"accounts/api\"\n"
	tests := []struct {
		name   string
		config string
		origin string
		want   bool
	}{
		{name: "turned on", config: host + "run_build = true\n", origin: "git@github.acme.internal:accounts/api.git", want: true},
		{name: "not said", config: host, origin: "git@github.acme.internal:accounts/api.git", want: true},
		{name: "turned off", config: host + "run_build = false\n", origin: "git@github.acme.internal:accounts/api.git"},
		{name: "another repository", config: host + "run_build = true\n", origin: "git@github.acme.internal:accounts/web.git"},
		{name: "no origin", config: host + "run_build = true\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo, bin, home := t.TempDir(), t.TempDir(), t.TempDir()
			gitIn(t, repo, "init", "-q", "-b", "main")
			if tt.origin != "" {
				gitIn(t, repo, "remote", "add", "origin", tt.origin)
			}
			write := func(path, content string, mode os.FileMode) {
				t.Helper()
				require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
				require.NoError(t, os.WriteFile(path, []byte(content), mode))
			}
			commit := func(message string) {
				t.Helper()
				gitIn(t, repo, "add", ".")
				gitIn(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", message)
			}
			java := filepath.Join(repo, "src", "main", "java", "Shop.java")
			write(filepath.Join(repo, "build.gradle"), "apply plugin: 'java'\n", 0o600)
			write(java, "class Shop {\n    int total() { return 1; }\n}\n", 0o600)
			commit("base")
			gitIn(t, repo, "checkout", "-q", "-b", "feature")
			write(java, "class Shop {\n    int total() { return 2; }\n}\n", 0o600)
			commit("feature")
			started := filepath.Join(home, "started")
			write(filepath.Join(bin, "jdtls"), "#!/bin/sh\ntouch '"+started+"'\n", 0o700)
			write(filepath.Join(home, "config", "trail", "config.toml"), tt.config, 0o600)
			state := filepath.Join(home, "state")

			// script gives trail the terminal it needs. A dumb one isn't asked for
			// its colors, which nothing here would answer.
			args := []string{"-q", "/dev/null", trail, "main..feature"}
			if runtime.GOOS == "linux" {
				args = []string{"-qec", trail + " main..feature", "/dev/null"}
			}
			cmd := exec.Command("script", args...)
			cmd.Dir = repo
			cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "TERM=dumb",
				"XDG_STATE_HOME="+state, "XDG_CONFIG_HOME="+filepath.Join(home, "config"))
			stdin, err := cmd.StdinPipe()
			require.NoError(t, err)
			require.NoError(t, cmd.Start())
			t.Cleanup(func() {
				_, _ = stdin.Write([]byte{3})
				_ = stdin.Close()
				_ = cmd.Wait()
			})

			require.Eventually(t, func() bool {
				log, err := os.ReadFile(filepath.Join(state, "trail", "trail.log"))
				return err == nil && walkEnded.Match(log)
			}, time.Minute, 50*time.Millisecond)

			_, err = os.Stat(started)
			assert.Equal(t, tt.want, err == nil, "jdtls started")
		})
	}
}
