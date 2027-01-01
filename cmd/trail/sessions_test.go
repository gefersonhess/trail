package main_test

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/store"
)

// patience is long because SQLite compiles itself when a program first opens
// the store: 6 seconds with the race detector, and several programs do so at
// once here.
const patience = 2 * time.Minute

type screenLine struct {
	Screen  string `json:"screen"`
	End     bool   `json:"end"`
	Waiting *struct {
		Count int `json:"count"`
	} `json:"waiting"`
	Error  string                     `json:"error"`
	Parts  map[string]json.RawMessage `json:"parts"`
	Result *struct {
		ID    int             `json:"id"`
		Value json.RawMessage `json:"value"`
		Error string          `json:"error"`
	} `json:"result"`
}

type sessions struct {
	in    io.WriteCloser
	lines chan screenLine
	state string
	done  chan error
	// raw is everything the program wrote, once it is done.
	raw *strings.Builder
}

func startSessions(t *testing.T, env ...string) *sessions {
	t.Helper()
	return startSessionsWith(t, nil, env...)
}

func startSessionsWith(t *testing.T, args []string, env ...string) *sessions {
	t.Helper()
	s := &sessions{lines: make(chan screenLine, 4096), state: t.TempDir(), done: make(chan error, 1), raw: &strings.Builder{}}
	cmd := exec.Command(binary, append([]string{"sessions", "-hosts", "github.test"}, args...)...)
	cmd.Env = append(os.Environ(), append([]string{"XDG_STATE_HOME=" + s.state, "XDG_CONFIG_HOME=" + t.TempDir()}, env...)...)
	in, err := cmd.StdinPipe()
	require.NoError(t, err)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Start())
	s.in = in
	go func() {
		defer close(s.lines)
		scanner := bufio.NewScanner(out)
		scanner.Buffer(nil, 16<<20)
		for scanner.Scan() {
			s.raw.WriteString(scanner.Text() + "\n")
			var line screenLine
			if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
				line = screenLine{Error: "not JSON: " + scanner.Text()}
			}
			s.lines <- line
		}
		s.done <- cmd.Wait()
	}()
	t.Cleanup(func() {
		_ = in.Close()
		select {
		case err := <-s.done:
			assert.NoError(t, err)
		case <-time.After(patience):
			_ = cmd.Process.Kill()
			t.Error("trail sessions didn't stop when its input ended")
		}
	})
	return s
}

func (s *sessions) send(t *testing.T, line string) {
	t.Helper()
	_, err := io.WriteString(s.in, line+"\n")
	require.NoError(t, err)
}

// until reads screen's lines until one makes ok true.
func (s *sessions) until(t *testing.T, screen string, ok func(line screenLine) bool) {
	t.Helper()
	timeout := time.After(patience)
	for {
		select {
		case line, open := <-s.lines:
			require.True(t, open, "trail sessions ended")
			require.NotContains(t, line.Error, "not JSON")
			if line.Screen == screen && ok(line) {
				return
			}
		case <-timeout:
			t.Fatalf("timed out waiting for %s", screen)
		}
	}
}

// part waits for a part that says want.
func part(name, want string) func(screenLine) bool {
	return func(line screenLine) bool { return strings.Contains(string(line.Parts[name]), want) }
}

func ended(line screenLine) bool { return line.End }

func TestSessions_EachPersonHasTheirOwnSettings(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	s.send(t, `{"screen":"a","list":{"person":"ana","tokens":[{"host":"github.test","token":"ana-token"}]}}`)
	s.until(t, "a", part("hosts", "github.test"))
	s.send(t, `{"screen":"b","list":{"person":"bruno","tokens":[]}}`)
	s.until(t, "b", part("settings", `"layout":"unified"`))
	s.send(t, `{"screen":"a","call":{"id":1,"method":"settings","params":{"layout":"side-by-side"}}}`)
	s.until(t, "a", part("settings", `"layout":"side-by-side"`))
	s.send(t, `{"screen":"a","end":true}`)
	s.until(t, "a", ended)

	s.send(t, `{"screen":"b","call":{"id":1,"method":"settings","params":{"tint":true}}}`)
	s.until(t, "b", part("settings", `"layout":"unified"`))
	assert.FileExists(t, filepath.Join(s.state, "trail", "team", "people", "ana", "trail.db"))
	assert.FileExists(t, filepath.Join(s.state, "trail", "team", "people", "bruno", "trail.db"))
}

func TestSessions_ALineThatMakesNoSenseHurtsNobody(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	s.send(t, `{"screen":"a","list":{"person":"ana"}}`)
	s.until(t, "a", part("list", `"pulls":[]`))
	for _, line := range []string{`nonsense`, `{}`, `{"screen":7}`, `{"screen":"a","list":{"person":"bruno"}}`} {
		s.send(t, line)
	}
	s.send(t, `{"screen":"nobody","call":{"id":1,"method":"settings","params":{}}}`)
	s.until(t, "nobody", func(line screenLine) bool { return line.End && line.Error == "this screen isn't open" })
	s.send(t, `{"screen":"c","list":{"person":"../ana"}}`)
	s.until(t, "c", func(line screenLine) bool { return line.End && line.Error != "" })
	s.send(t, `{"screen":"a","call":{"id":1,"method":"follow","params":{"host":"github.test","repo":"acme/shop"}}}`)
	s.until(t, "a", part("hosts", `"acme/shop"`))
}

func TestSessions_FollowsAnInbox(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	s.send(t, `{"screen":"f","follow":{"person":"ana","tokens":[]}}`)
	s.until(t, "f", func(line screenLine) bool {
		return line.Waiting != nil && line.Waiting.Count == 0
	})
	s.send(t, `{"screen":"f","end":true}`)
	s.until(t, "f", ended)
}

func TestSessions_ListsPullRequests(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	s.send(t, `{"screen":"l","list":{"person":"ana","tokens":[]}}`)
	s.until(t, "l", part("list", `"pulls":[]`))
	s.send(t, `{"screen":"l","call":{"id":1,"method":"follow","params":{"host":"github.test","repo":"acme/shop"}}}`)
	s.until(t, "l", part("hosts", `"acme/shop"`))
	s.until(t, "l", func(line screenLine) bool {
		return line.Result != nil && line.Result.ID == 1 && line.Result.Error == ""
	})
	s.send(t, `{"screen":"l","end":true}`)
	s.until(t, "l", ended)
}

func TestSessions_WhoeverRunsItHasTheirTerminalsInbox(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	require.NoError(t, config.Save(filepath.Join(home, "trail", "config.toml"), config.Config{Hosts: []config.Host{
		{Name: "work.test", Repos: []config.Repo{{Name: "acme/shop"}}},
	}}))
	db, err := store.Open(t.Context(), filepath.Join(home, "trail", "trail.db"))
	require.NoError(t, err)
	require.NoError(t, db.PutPulls(t.Context(), "work.test", "acme/shop", []store.Pull{{
		Host: "work.test", Repo: "acme/shop", Number: 7, Title: "Retry failed payments", Section: store.SectionRequested, UpdatedAt: time.Now(),
	}}))
	require.NoError(t, db.Close())
	files := []string{"XDG_STATE_HOME=" + home, "XDG_CONFIG_HOME=" + home}

	t.Run("with -own", func(t *testing.T) {
		s := startSessionsWith(t, []string{"-own"}, files...)
		s.send(t, `{"screen":"o","list":{"person":"ana","own":true}}`)
		s.until(t, "o", part("list", "Retry failed payments"))
		s.send(t, `{"screen":"b","list":{"person":"bruno"}}`)
		s.until(t, "b", part("list", `"pulls":[]`))
	})
	t.Run("never without -own", func(t *testing.T) {
		s := startSessionsWith(t, nil, files...)
		s.send(t, `{"screen":"o","list":{"person":"ana","own":true}}`)
		s.until(t, "o", func(line screenLine) bool { return line.End && line.Error != "" })
	})
}

// Whoever starts the server has sign-ins of their own, and none of them may
// reach GitHub for somebody else.
func TestSessions_TokensStayOutOfFilesAndOutput(t *testing.T) {
	t.Parallel()
	const secret = "ghp_ana_secret"
	bin := t.TempDir()
	asked := filepath.Join(bin, "asked")
	require.NoError(t, os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\ntouch '"+asked+"'\necho owner-token\n"), 0o700))
	s := startSessions(t, "TRAIL_GITHUB_TOKEN=owner-token", "TRAIL_LOG=debug", "PATH="+bin+":"+os.Getenv("PATH"))
	s.send(t, `{"screen":"a","list":{"person":"ana","tokens":[{"host":"github.test","token":"`+secret+`"}]}}`)
	s.until(t, "a", part("list", `"pulls":[]`))
	s.send(t, `{"screen":"b","list":{"person":"bruno","tokens":[{"host":"github.test","token":"`+secret+`"}`)
	s.send(t, `{"screen":"a","end":true}`)
	s.until(t, "a", ended)
	require.NoError(t, s.in.Close())
	for range s.lines {
		continue
	}
	assert.NoFileExists(t, asked, "gh is the server owner's sign-in")
	assert.NotContains(t, s.raw.String(), secret)
	require.NoError(t, filepath.WalkDir(s.state, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		assert.NotContains(t, string(data), secret, path)
		return nil
	}))
}
