//go:build integration

package tui_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/server"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

// oneRepo has a clone of every repository: the shop.
type oneRepo struct {
	dir   string
	asked chan protocol.PullRequest
}

func (r oneRepo) Commits(_ context.Context, pull protocol.PullRequest) (base, head string, err error) {
	r.asked <- pull
	return "main", "feature", nil
}

func (r oneRepo) Clone(context.Context, protocol.PullRequest, ...string) (string, error) {
	return r.dir, nil
}

// runShared starts the app as trail runs it for a person on a shared server.
func runShared(t *testing.T, opts tui.Options, pulls server.Pulls) *teatest.TestModel {
	t.Helper()
	opts.Theme, opts.Version, opts.Shared = themeNamed(t, "solarized-dark"), "test", true
	return runOn(t, opts, func(in io.Reader, out io.Writer) error {
		ctx := context.Background()
		s := server.New(ctx, server.Config{Version: "test"})
		defer s.Close(ctx)
		return s.Session(ctx, in, out, server.Client{Pulls: pulls})
	})
}

func sharedInbox(t *testing.T) *store.Store {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(context.Background(), "github.com", "acme/shop", []store.Pull{
		{Number: 7, Title: "Add tax", URL: "https://github.com/acme/shop/pull/7", Section: store.SectionWaiting, UpdatedAt: time.Now()},
	}))
	return db
}

func TestShared_OpensAPullRequestByName(t *testing.T) {
	t.Parallel()
	github := oneRepo{dir: shopRepo(t), asked: make(chan protocol.PullRequest, 1)}
	tm := runShared(t, tui.Options{Store: sharedInbox(t)}, github)
	waitForText(t, tm, "Add tax")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "Total")
	quit(t, tm)
	assert.Equal(t, protocol.PullRequest{Host: "github.com", Repo: "acme/shop", Number: 7}, <-github.asked)
}

func TestShared_LinksOpenWhereTheReviewerIs(t *testing.T) {
	t.Parallel()
	opened := make(chan string, 1)
	tm := runShared(t, tui.Options{Store: sharedInbox(t), OpenURL: func(_ context.Context, url string) error {
		opened <- url
		return nil
	}}, nil)
	waitForText(t, tm, "Add tax")
	tm.Send(runes("o"))
	select {
	case url := <-opened:
		assert.Equal(t, "https://github.com/acme/shop/pull/7", url)
	case <-time.After(waitFor):
		t.Fatal("the link never opened")
	}
	quit(t, tm)
}

func TestShared_NoEditorRuns(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "editor")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\ntouch '"+ran+"'\n"), 0o700))
	t.Setenv("VISUAL", script)
	for _, key := range []string{"e", "E"} {
		t.Run(key, func(t *testing.T) {
			github := oneRepo{dir: shopRepo(t), asked: make(chan protocol.PullRequest, 1)}
			tm := runShared(t, tui.Options{Store: sharedInbox(t)}, github)
			waitForText(t, tm, "Add tax")
			tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
			waitForText(t, tm, "1 path through the change")
			tm.Send(runes("1"))
			waitForText(t, tm, "return sum + sum/10")
			tm.Send(runes(key))
			waitForText(t, tm, "your editor doesn't")
			quit(t, tm)
			assert.NoFileExists(t, ran)
		})
	}
}

func TestShared_SettingsLeaveOutWhatTheServersOwnerDecides(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Config{Hosts: []config.Host{{Name: "github.com", Repos: []config.Repo{{Name: "acme/shop"}}}}}
	tm := runShared(t, tui.Options{Config: cfg, ConfigPath: path}, nil)
	tm.Send(alt("3"))
	waitForText(t, tm, "check every")
	view := ansi.Strip(quit(t, tm))
	assert.NotContains(t, view, "sign in")
	assert.NotContains(t, view, "ai allowed")
	assert.NotContains(t, view, "ai agent")
	assert.NotContains(t, view, path, "where the server keeps files is nobody else's business")
	assert.Contains(t, view, "acme/shop")
}
