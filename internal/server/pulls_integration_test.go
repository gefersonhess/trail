//go:build integration

package server_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/server"
)

// person stands in for GitHub as one person sees it.
type person struct {
	mu     sync.Mutex
	dir    string
	says   error
	cloned int
}

func (p *person) Commits(context.Context, protocol.PullRequest) (base, head string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return "main", "feature", p.says
}

func (p *person) Clone(context.Context, protocol.PullRequest, ...string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cloned++
	return p.dir, nil
}

func (p *person) answer(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.says = err
}

func (p *person) clones() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cloned
}

var errNoAccess = protocol.NewError(protocol.NoAccess, "github.com doesn't show you acme/api")

const pullOne = `{"repo":{"host":"github.com","name":"acme/api"},"pull":1}`

func TestPulls_ASessionOfAPersonOpensOnlyWhatTheirHostShows(t *testing.T) {
	t.Parallel()
	dir := goModule(t)
	ctx := context.Background()
	s := server.New(ctx, server.Config{Version: "test"})
	defer s.Close(ctx)
	allowed, refused := &person{dir: dir}, &person{dir: dir, says: errNoAccess}
	ana, bruno := talk(ctx, t, s, server.Client{Pulls: allowed}), talk(ctx, t, s, server.Client{Pulls: refused})

	assert.Equal(t, 0, ana.ask(t, "review/open", pullOne))
	assert.Equal(t, 1002, ana.ask(t, "review/open", `{"repo":{"path":"`+dir+`"},"base":"main","head":"feature"}`), "a folder")
	assert.Equal(t, -32602, ana.ask(t, "review/open", strings.TrimSuffix(pullOne, "}")+`,"runBuild":true}`), "a build")

	assert.Equal(t, 0, ana.ask(t, "review/open", strings.TrimSuffix(pullOne, "}")+`,"base":"feature^","head":"feature"}`), "one commit")
	assert.NotZero(t, ana.ask(t, "review/open", strings.TrimSuffix(pullOne, "}")+`,"base":"nowhere","head":"feature"}`), "an unknown commit")

	assert.Equal(t, 1014, bruno.ask(t, "review/open", pullOne))
	assert.Zero(t, refused.clones(), "the clone Ana's review made isn't looked at for someone without access")
	ana.end(t)
	bruno.end(t)
}

func TestPulls_ASessionOfNobodyOpensOnlyFolders(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := server.New(ctx, server.Config{Version: "test"})
	defer s.Close(ctx)
	c := talk(ctx, t, s, server.Client{})
	assert.Equal(t, 1002, c.ask(t, "review/open", pullOne))
	c.end(t)
}

func TestPulls_AccessIsCheckedAgain(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		recheck   time.Duration
		says      error
		want      int
		wantAfter int
	}{
		{name: "refused, and the review closes", recheck: time.Nanosecond, says: errNoAccess, want: 1014, wantAfter: 1004},
		{name: "unanswered, and the review stays", recheck: time.Nanosecond, says: errors.New("no route to host"), want: 1011, wantAfter: 0},
		{name: "not before it is due", says: errNoAccess, want: 0, wantAfter: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			s := server.New(ctx, server.Config{Version: "test", Recheck: tt.recheck})
			defer s.Close(ctx)
			github := &person{dir: goModule(t)}
			c := talk(ctx, t, s, server.Client{Pulls: github})
			require.Equal(t, 0, c.ask(t, "review/open", pullOne))

			github.answer(tt.says)
			assert.Equal(t, tt.want, c.ask(t, "review/fileDiff", `{"review":"r1","path":"a.go"}`))
			github.answer(nil)
			assert.Equal(t, tt.wantAfter, c.ask(t, "review/commits", `{"review":"r1"}`))
			c.end(t)
		})
	}
}

func TestPulls_EveryReadChecksAccess(t *testing.T) {
	t.Parallel()
	reads := map[string]string{
		"review/commits":     `{"review":"r1"}`,
		"review/file":        `{"review":"r1","side":"head","path":"a.go"}`,
		"review/fileDiff":    `{"review":"r1","path":"a.go"}`,
		"review/image":       `{"review":"r1","side":"head","path":"a.png"}`,
		"review/peek":        `{"review":"r1","side":"head","name":"B","fromPath":"a.go"}`,
		"review/projections": `{"review":"r1"}`,
	}
	for method, params := range reads {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			s := server.New(ctx, server.Config{Version: "test", Recheck: time.Nanosecond})
			defer s.Close(ctx)
			github := &person{dir: goModule(t)}
			c := talk(ctx, t, s, server.Client{Pulls: github})
			require.Equal(t, 0, c.ask(t, "review/open", pullOne))
			github.answer(errNoAccess)
			assert.Equal(t, 1014, c.ask(t, method, params))
			c.end(t)
		})
	}
}

func TestPulls_OpenedTogetherWalksOnce(t *testing.T) {
	t.Parallel()
	dir := goModule(t)
	var logs syncBuffer
	ctx := logging.With(context.Background(), slog.New(slog.NewTextHandler(&logs, nil)))
	s := server.New(ctx, server.Config{Version: "test"})
	defer s.Close(ctx)
	ana := talk(ctx, t, s, server.Client{Pulls: &person{dir: dir}})
	bruno := talk(ctx, t, s, server.Client{Pulls: &person{dir: dir}})
	require.Equal(t, 0, ana.ask(t, "review/open", pullOne))
	require.Equal(t, 0, bruno.ask(t, "review/open", pullOne))
	assert.Equal(t, 1, ana.paths(t))
	assert.Equal(t, 1, bruno.paths(t))
	assert.Equal(t, 1, strings.Count(logs.String(), "walk.cached"), "one of them waited and found the other's paths")
	ana.end(t)
	bruno.end(t)
}

func TestPulls_AFolderTheirSessionWorksIn(t *testing.T) {
	t.Parallel()
	mine, other := goModule(t), goModule(t)
	ctx := context.Background()
	s := server.New(ctx, server.Config{Version: "test"})
	defer s.Close(ctx)
	ana := talk(ctx, t, s, server.Client{Pulls: &person{dir: mine}, Folder: mine})

	assert.Equal(t, 0, ana.ask(t, "folder/read", `{"repo":{"path":"`+mine+`"}}`))
	assert.Equal(t, 1002, ana.ask(t, "folder/read", `{"repo":{"path":"`+other+`"}}`), "someone else's folder")
	assert.Equal(t, -32602, ana.ask(t, "folder/read", `{}`), "no folder")

	folder := `{"repo":{"path":"` + mine + `"},"base":"main","head":"feature"`
	assert.Equal(t, 0, ana.ask(t, "review/open", folder+"}"))
	assert.Equal(t, 1002, ana.ask(t, "review/open", `{"repo":{"path":"`+other+`"},"base":"main","head":"feature"}`), "someone else's folder")
	assert.Equal(t, -32602, ana.ask(t, "review/open", folder+`,"runBuild":true}`), "a build")
	assert.Equal(t, -32602, ana.ask(t, "review/open", folder+`,"fetch":"origin"}`), "a fetch without a token of theirs")
	ana.end(t)
}
