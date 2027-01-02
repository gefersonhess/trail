package reviewing_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

type listed struct {
	Problem string
	Pulls   []struct {
		Repo, Title, Section, Event, Tone string
		Number                            int
		Muted, Sizing, Discussion         bool
		Commits                           []string
		Size                              *struct {
			Paths, Changes, Untested int
			Older                    bool
		}
	}
}

type host struct {
	Name, Error string
	AI, Listed  bool
	Repos       []struct {
		Name, Watch         string
		Notify              []string
		Drafts, Discussions bool
	}
}

// lister is a page with the list open.
type lister struct {
	*reviewing.List
	store *store.Store
	path  string
	mu    sync.Mutex
	parts map[string]json.RawMessage
}

func (l *lister) read(t *testing.T, name string, out any) {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.parts[name] != nil {
		require.NoError(t, json.Unmarshal(l.parts[name], out))
	}
}

func (l *lister) list(t *testing.T) listed {
	t.Helper()
	var out listed
	l.read(t, "list", &out)
	return out
}

func (l *lister) hosts(t *testing.T) []host {
	t.Helper()
	var out []host
	l.read(t, "hosts", &out)
	return out
}

func (l *lister) ask(t *testing.T, method, params string) error {
	t.Helper()
	_, err := l.Ask(t.Context(), method, json.RawMessage(params))
	return err
}

// walker answers every review with one that has its paths before its answer,
// as a small change does.
func walker(t *testing.T) *reviewing.Conn {
	t.Helper()
	in, toServer := io.Pipe()
	fromServer, out := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = out.Close() }()
		greeted := false
		for lines := bufio.NewScanner(in); lines.Scan(); {
			var req struct {
				ID     int64
				Method string
			}
			if json.Unmarshal(lines.Bytes(), &req) != nil {
				return
			}
			answer := `"result":{}`
			switch req.Method {
			case protocol.MethodInitialize:
				if greeted {
					answer = `"error":{"code":-32600,"message":"twice"}`
				}
				greeted = true
			case protocol.MethodReviewOpen:
				_, _ = io.WriteString(out, `{"jsonrpc":"2.0","method":"`+protocol.NotifyPaths+`","params":{"review":"r1","final":true,"paths":[{"id":"p","untested":["a"]}]}}`+"\n")
				answer = `"result":{"review":"r1","commits":{"head":"h1"},"nodes":[{"id":"a","status":"changed"},{"id":"b","status":"context"}]}`
			}
			if _, err := fmt.Fprintf(out, `{"jsonrpc":"2.0","id":%d,%s}`+"\n", req.ID, answer); err != nil {
				return
			}
		}
	}()
	conn := reviewing.Dial(t.Context(), fromServer, toServer)
	t.Cleanup(func() {
		assert.NoError(t, conn.Close())
		<-done
	})
	return conn
}

func openList(t *testing.T, cfg config.Config, pulls ...store.Pull) *lister {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(t.Context(), filepath.Join(dir, "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(t.Context(), "ghe.test", "acme/shop", pulls))
	l := &lister{store: db, path: filepath.Join(dir, "config.toml"), parts: map[string]json.RawMessage{}}
	require.NoError(t, config.Save(l.path, cfg))
	l.List = reviewing.NewList(walker(t), reviewing.ListOptions{
		Store: db, ConfigPath: l.path, Hosts: []string{"github.com", "ghe.test"},
		Tell: func(part string, value json.RawMessage) {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.parts[part] = value
		},
	})
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		l.Run(ctx)
	}()
	t.Cleanup(func() {
		stop()
		<-done
	})
	require.Eventually(t, func() bool { return l.list(t).Pulls != nil }, 5*time.Second, 5*time.Millisecond)
	return l
}

func TestList_Pulls(t *testing.T) {
	t.Parallel()
	now := time.Now()
	l := openList(
		t, config.Config{},
		store.Pull{Number: 1, Title: "old", Section: store.SectionWatching, Author: "bo", UpdatedAt: now.Add(-time.Hour)},
		store.Pull{Number: 2, Title: "answered", Section: store.SectionWaiting, Badge: "2 replies", UpdatedAt: now, Since: []store.Commit{{Subject: "Round up"}}},
		store.Pull{Number: 3, Title: "mine", Section: store.SectionYours, Badge: "failing", UpdatedAt: now, HeadSHA: "h1"},
		store.Pull{Number: 4, Title: "ideas", Kind: store.KindDiscussion, Section: store.SectionRequested, Badge: "new", UpdatedAt: now},
	)

	pulls := l.list(t).Pulls
	require.Len(t, pulls, 4)
	var order []string
	for _, p := range pulls {
		order = append(order, fmt.Sprintf("%d %s %s %s", p.Number, p.Section, p.Event, p.Tone))
	}
	assert.Equal(t, []string{"2 waiting 2 replies urgent", "4 requested new new", "3 yours failing bad", "1 watching by bo quiet"}, order)
	assert.Equal(t, []string{"Round up"}, pulls[0].Commits)
	assert.True(t, pulls[1].Discussion)

	require.NoError(t, l.ask(t, "done", `{"host":"ghe.test","repo":"acme/shop","number":2,"done":true}`))
	require.NoError(t, l.ask(t, "mute", `{"host":"ghe.test","repo":"acme/shop","number":1,"muted":true}`))
	for _, p := range l.list(t).Pulls {
		switch p.Number {
		case 1:
			assert.True(t, p.Muted)
		case 2:
			assert.Equal(t, "done", p.Section)
		}
	}
	require.ErrorIs(t, l.ask(t, "done", `{"host":"ghe.test","repo":"acme/shop","number":9,"done":true}`), store.ErrNotFound)

	for range 2 {
		require.NoError(t, l.ask(t, "size", `{"host":"ghe.test","repo":"acme/shop","number":3}`))
	}
	for _, p := range l.list(t).Pulls {
		if p.Number == 3 {
			require.NotNil(t, p.Size)
			assert.Equal(t, []int{1, 1, 1}, []int{p.Size.Paths, p.Size.Changes, p.Size.Untested})
			assert.False(t, p.Size.Older)
			assert.False(t, p.Sizing)
		}
	}
	require.Error(t, l.ask(t, "size", `{"host":"ghe.test","repo":"acme/shop","number":4}`), "a discussion has no code")

	require.NoError(t, l.store.PutPulls(t.Context(), "ghe.test", "acme/shop", nil))
	assert.Eventually(t, func() bool { return len(l.list(t).Pulls) == 0 }, 5*time.Second, 10*time.Millisecond, "trail watch's news shows by itself")
}

func TestList_Repositories(t *testing.T) {
	t.Parallel()
	l := openList(t, config.Config{Hosts: []config.Host{{Name: "work.test", AI: true}}})
	names := func() (out []string) {
		for _, h := range l.hosts(t) {
			out = append(out, h.Name)
		}
		return out
	}
	assert.Equal(t, []string{"work.test", "github.com", "ghe.test"}, names())

	require.NoError(t, l.ask(t, "follow", `{"host":"ghe.test","repo":" acme/shop "}`))
	shop := l.hosts(t)[1]
	assert.Equal(t, "ghe.test", shop.Name)
	require.Len(t, shop.Repos, 1)
	assert.Equal(t, "acme/shop", shop.Repos[0].Name)
	assert.Equal(t, []string{"requests", "replies", "pushes"}, shop.Repos[0].Notify)
	assert.True(t, shop.Repos[0].Drafts)

	for params, why := range map[string]string{
		`{"host":"ghe.test","repo":"Acme/shop"}`:         "follow this repository already",
		`{"host":"ghe.test","repo":"shop"}`:              "owner/name",
		`{"host":"evil.test","repo":"acme/shop"}`:        "doesn't follow repositories on that host",
		`{"host":"ghe.test","repo":"acme/shop/../../x"}`: "owner/name",
	} {
		require.ErrorContains(t, l.ask(t, "follow", params), why)
	}

	require.NoError(t, l.ask(t, "repo", `{"host":"ghe.test","repo":"acme/shop","watch":"involved","notify":["replies"],"drafts":false,"discussions":true}`))
	repo := l.hosts(t)[1].Repos[0]
	assert.Equal(t, "involved", repo.Watch)
	assert.Equal(t, []string{"replies"}, repo.Notify)
	assert.False(t, repo.Drafts)
	assert.True(t, repo.Discussions)
	require.NoError(t, l.ask(t, "repo", `{"host":"ghe.test","repo":"acme/shop","notify":[]}`))
	repo = l.hosts(t)[1].Repos[0]
	assert.Empty(t, repo.Notify, "nothing alerts them")
	assert.Equal(t, "involved", repo.Watch, "the rest stays")
	require.Error(t, l.ask(t, "repo", `{"host":"ghe.test","repo":"acme/shop","notify":["emails"]}`))

	require.NoError(t, l.ask(t, "host", `{"host":"ghe.test","ai":true}`))
	assert.True(t, l.hosts(t)[1].AI)
	require.NoError(t, l.ask(t, "unfollow", `{"host":"ghe.test","repo":"acme/shop"}`))
	assert.Empty(t, l.hosts(t)[1].Repos)
	require.NoError(t, l.ask(t, "forgetHost", `{"host":"work.test"}`))
	assert.Equal(t, []string{"ghe.test", "github.com"}, names())
}

func TestList_Settings(t *testing.T) {
	t.Parallel()
	l := openList(t, config.Config{Theme: "light"})
	type settings struct {
		Layout, Instructions           string
		Tint, SeenOnScroll             bool
		Files, Titles, Labels, Authors []string
	}
	now := func() (out settings) {
		l.read(t, "settings", &out)
		return out
	}
	assert.Equal(t, settings{Layout: "unified", SeenOnScroll: true, Files: []string{}, Titles: []string{}, Labels: []string{}, Authors: []string{}}, now())

	require.NoError(t, l.ask(t, "settings", `{"layout":"side-by-side","tint":true,"seenOnScroll":false,"instructions":" Mind the money. ",
		"files":["vendor/**",""," *.pb.go "],"titles":["chore*"],"labels":["wip"],"authors":["bot"]}`))
	want := settings{
		Layout: "side-by-side", Tint: true, Instructions: "Mind the money.",
		Files: []string{"vendor/**", "*.pb.go"}, Titles: []string{"chore*"}, Labels: []string{"wip"}, Authors: []string{"bot"},
	}
	assert.Equal(t, want, now())
	require.ErrorContains(t, l.ask(t, "settings", `{"titles":["[a"]}`), "glob")
	assert.Equal(t, want, now())

	cfg, err := config.Load(l.path)
	require.NoError(t, err)
	assert.Equal(t, "light", cfg.Theme, "the terminal app's other settings stay")
	assert.Equal(t, config.LayoutSideBySide, cfg.Review.Layout)
	cfg.Review.Layout = config.LayoutUnified
	require.NoError(t, config.Save(l.path, cfg))
	assert.Eventually(t, func() bool { return now().Layout == "unified" }, 5*time.Second, 10*time.Millisecond, "what the terminal app changed shows")
}
