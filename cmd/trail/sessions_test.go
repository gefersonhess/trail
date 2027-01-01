package main_test

import (
	"bufio"
	"encoding/json"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
	Screen  string                     `json:"screen"`
	Page    map[string]json.RawMessage `json:"page"`
	Copy    string                     `json:"copy"`
	Open    string                     `json:"open"`
	End     bool                       `json:"end"`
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

// drawnBox is a box of the page: rows of spans, each its text, its style and
// maybe its width.
type drawnBox struct {
	Name string `json:"name"`
	Rows []struct {
		Spans [][]any `json:"s"`
		Other [][]any `json:"o"`
	} `json:"rows"`
}

func (l screenLine) boxes(t *testing.T) []drawnBox {
	t.Helper()
	var out []drawnBox
	for _, name := range slices.Sorted(maps.Keys(l.Page)) {
		if name != "popup" && !strings.HasPrefix(name, "box") {
			continue
		}
		var b *drawnBox
		require.NoError(t, json.Unmarshal(l.Page[name], &b), name)
		if b != nil {
			out = append(out, *b)
		}
	}
	return out
}

// text is what the line's boxes say, row by row.
func (l screenLine) text(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	for _, box := range l.boxes(t) {
		for _, row := range box.Rows {
			for _, span := range append(row.Spans, row.Other...) {
				if text, ok := span[0].(string); ok {
					b.WriteString(text)
				}
			}
			b.WriteString("\n")
		}
	}
	return b.String()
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

// until reads lines until one makes ok true, given everything its screen has
// drawn since the call, and returns that text.
func (s *sessions) until(t *testing.T, screen string, ok func(drawn string, line screenLine) bool) string {
	t.Helper()
	var drawn strings.Builder
	timeout := time.After(patience)
	for {
		select {
		case line, open := <-s.lines:
			require.True(t, open, "trail sessions ended; %s drew: %s", screen, drawn.String())
			require.NotContains(t, line.Error, "not JSON")
			if line.Screen != screen {
				continue
			}
			drawn.WriteString(line.text(t))
			if ok(drawn.String(), line) {
				return drawn.String()
			}
		case <-timeout:
			t.Fatalf("timed out; %s drew: %s", screen, drawn.String())
		}
	}
}

func drew(text string) func(string, screenLine) bool {
	return func(drawn string, _ screenLine) bool { return strings.Contains(drawn, text) }
}

// A span names its style, and says how wide a character is that a browser's
// font may draw at another width.
func TestSessions_SpansNameTheirStyle(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	s.send(t, `{"screen":"a","start":{"person":"ana","cols":120,"rows":40}}`)
	s.until(t, "a", drew("Nothing yet"))
	s.send(t, `{"screen":"a","input":"\u001b3"}`)
	styled, wide := false, false
	s.until(t, "a", func(_ string, line screenLine) bool {
		for _, box := range line.boxes(t) {
			for _, row := range box.Rows {
				for _, span := range row.Spans {
					styled = styled || span[1] == "muted"
					wide = wide || span[0] == "▸" && len(span) == 3 && span[2] == 1.0
				}
			}
		}
		return styled && wide
	})
}

func ended(_ string, line screenLine) bool { return line.End }

func TestSessions_RunsAnAppForEachPerson(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	s.send(t, `{"screen":"a","start":{"person":"ana","cols":120,"rows":40,"tokens":[{"host":"github.test","token":"ana-token"}]}}`)
	s.until(t, "a", drew("Nothing yet. Add the repositories you review in settings."))
	s.send(t, `{"screen":"b","start":{"person":"bruno","cols":120,"rows":40,"tokens":[]}}`)
	s.until(t, "b", drew("Nothing yet"))

	s.send(t, `{"screen":"a","input":"\u001b3"}`)
	s.until(t, "a", drew("github.test"))
	assert.FileExists(t, filepath.Join(s.state, "trail", "team", "people", "ana", "trail.db"))
	assert.FileExists(t, filepath.Join(s.state, "trail", "team", "people", "bruno", "trail.db"))

	s.send(t, `{"screen":"a","end":true}`)
	s.until(t, "a", ended)
	s.send(t, `{"screen":"b","input":"?"}`)
	s.until(t, "b", drew("next and previous screen"))
}

// A page that comes back is empty: its size brings every part.
func TestSessions_ASizeDrawsEverythingAgain(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	s.send(t, `{"screen":"a","start":{"person":"ana","cols":120,"rows":40}}`)
	s.until(t, "a", drew("Nothing yet"))
	s.send(t, `{"screen":"a","input":"\u001b3"}`)
	s.until(t, "a", drew("+ add a host"))
	s.send(t, `{"screen":"a","size":[120,40]}`)
	s.until(t, "a", func(_ string, line screenLine) bool {
		names := slices.Sorted(maps.Keys(line.Page))
		return slices.Equal(names, []string{"box0", "box1", "box2", "columns", "foot", "head", "notes", "popup", "suggestions"}) &&
			strings.Contains(line.text(t), "+ add a host")
	})
}

// What didn't change isn't sent: moving in one box leaves the others alone.
func TestSessions_AKeySendsOnlyWhatChanged(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	s.send(t, `{"screen":"a","start":{"person":"ana","cols":120,"rows":40}}`)
	s.until(t, "a", drew("Nothing yet"))
	s.send(t, `{"screen":"a","input":"?"}`)
	s.until(t, "a", func(_ string, line screenLine) bool {
		_, list := line.Page["box2"]
		_, popup := line.Page["popup"]
		require.False(t, list && popup, "the list was sent again with the keys")
		return popup
	})
}

func TestSessions_TheMousePicksWhatItIsOver(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	s.send(t, `{"screen":"a","start":{"person":"ana","cols":120,"rows":40}}`)
	s.until(t, "a", drew("Nothing yet"))
	s.send(t, `{"screen":"a","mouse":{"tab":2}}`)
	s.until(t, "a", drew("+ add a host"))
	s.send(t, `{"screen":"a","mouse":{"did":"press","box":0,"row":6,"cell":3}}`)
	s.until(t, "a", drew("side-by-side"))
}

func TestSessions_QuittingEndsOnlyThatScreen(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	for _, id := range []string{"a", "b"} {
		s.send(t, `{"screen":"`+id+`","start":{"person":"ana","cols":120,"rows":40}}`)
		s.until(t, id, drew("Nothing yet"))
	}
	s.send(t, `{"screen":"a","input":"\u0003"}`)
	// Keys that were on their way when the app ended go nowhere.
	for range 50 {
		s.send(t, `{"screen":"a","input":"j"}`)
	}
	s.until(t, "a", ended)
	s.send(t, `{"screen":"b","input":"?"}`)
	s.until(t, "b", drew("next and previous screen"))
}

func TestSessions_ALineThatMakesNoSenseHurtsNobody(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	s.send(t, `{"screen":"a","start":{"person":"ana","cols":120,"rows":40}}`)
	s.until(t, "a", drew("Nothing yet"))
	for _, line := range []string{`nonsense`, `{}`, `{"screen":7}`, `{"screen":"a","start":{"person":"bruno"}}`} {
		s.send(t, line)
	}
	s.send(t, `{"screen":"nobody","input":"j"}`)
	s.until(t, "nobody", func(_ string, line screenLine) bool { return line.End && line.Error == "this screen isn't open" })
	s.send(t, `{"screen":"c","start":{"person":"../ana","cols":120,"rows":40}}`)
	s.until(t, "c", func(_ string, line screenLine) bool { return line.End && line.Error != "" })
	s.send(t, `{"screen":"a","input":"?"}`)
	s.until(t, "a", drew("next and previous screen"))
}

func TestSessions_FollowsAnInboxWithoutAnApp(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	s.send(t, `{"screen":"f","follow":{"person":"ana","tokens":[]}}`)
	s.until(t, "f", func(_ string, line screenLine) bool {
		return line.Waiting != nil && line.Waiting.Count == 0 && line.Page == nil
	})
	s.send(t, `{"screen":"f","end":true}`)
	s.until(t, "f", ended)
}

func TestSessions_ListsPullRequests(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	s.send(t, `{"screen":"l","list":{"person":"ana","tokens":[]}}`)
	part := func(name, want string) func(string, screenLine) bool {
		return func(_ string, line screenLine) bool { return strings.Contains(string(line.Parts[name]), want) }
	}
	s.until(t, "l", part("list", `"pulls":[]`))
	s.send(t, `{"screen":"l","call":{"id":1,"method":"follow","params":{"host":"github.test","repo":"acme/shop"}}}`)
	s.until(t, "l", part("hosts", `"acme/shop"`))
	s.until(t, "l", func(_ string, line screenLine) bool {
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
		s.send(t, `{"screen":"o","start":{"person":"ana","own":true,"cols":120,"rows":40}}`)
		s.until(t, "o", drew("Retry failed payments"))
		s.send(t, `{"screen":"b","start":{"person":"bruno","cols":120,"rows":40}}`)
		s.until(t, "b", drew("Nothing yet"))
	})
	t.Run("never without -own", func(t *testing.T) {
		s := startSessionsWith(t, nil, files...)
		s.send(t, `{"screen":"o","start":{"person":"ana","own":true,"cols":120,"rows":40}}`)
		s.until(t, "o", func(_ string, line screenLine) bool { return line.End && line.Error != "" })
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
	s.send(t, `{"screen":"a","start":{"person":"ana","cols":120,"rows":40,"tokens":[{"host":"github.test","token":"`+secret+`"}]}}`)
	s.until(t, "a", drew("Nothing yet"))
	s.send(t, `{"screen":"b","start":{"person":"bruno","cols":120,"rows":40,"tokens":[{"host":"github.test","token":"`+secret+`"}`)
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
