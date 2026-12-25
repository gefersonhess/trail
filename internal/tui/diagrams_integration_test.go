//go:build integration

package tui_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/mermaid"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

const (
	imageCell    = "\U0010EEEE"
	noImages     = "this terminal doesn't show images"
	stateDiagram = "```mermaid\nstateDiagram-v2\n  [*] --> New\n  New --> Reading: open\n  Reading --> [*]\n```"
)

// diagramRenderer is shared and has drawn once, so no test waits for the
// engines to load.
var diagramRenderer = sync.OnceValues(func() (*mermaid.Renderer, error) {
	r := mermaid.New("")
	_, err := r.Draw(context.Background(), mermaid.Diagram{Source: "graph LR\n  A --> B", Width: 400})
	return r, err
})

// imageTerminal is a terminal that shows images. sent, once the app quit,
// is all it was sent beside the frames.
type imageTerminal struct {
	*tui.Graphics
	read, write *os.File
}

func newImageTerminal(t *testing.T) *imageTerminal {
	t.Helper()
	read, write, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, read.Close()) })
	return &imageTerminal{Graphics: tui.NewGraphics(write), read: read, write: write}
}

func (i *imageTerminal) sent(t *testing.T) string {
	t.Helper()
	done := make(chan string)
	go func() {
		out, err := io.ReadAll(i.read)
		assert.NoError(t, err)
		done <- string(out)
	}()
	_, err := i.Write(nil)
	require.NoError(t, err)
	require.NoError(t, i.write.Close())
	return <-done
}

// runDiagrams opens discussion 418 with body, wide and with its thread
// hidden, on a terminal that shows images unless term is nil. Without one,
// it waits for the warning a diagram brings, which the first key clears.
func runDiagrams(t *testing.T, gh *discussionGitHub, term *imageTerminal, cfg config.Config) *teatest.TestModel {
	t.Helper()
	client := gh.serve(t)
	opts := tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Config: cfg,
		Review:    &tui.Review{Discussion: &tui.DiscussionRef{Host: "h", Repo: "o/shop", Number: 418}},
		Forge:     func(string) *forge.Client { return client },
		Clipboard: gh.copy,
	}
	if term != nil {
		r, err := diagramRenderer()
		require.NoError(t, err)
		opts.Graphics, opts.Diagrams = term.Graphics, r
	}
	tm := run(t, opts)
	tm.Send(tea.WindowSizeMsg{Width: 160, Height: 46})
	if term == nil && (cfg.Review.Images == nil || *cfg.Review.Images) && strings.Contains(gh.body, "```mermaid") {
		waitForAll(t, tm, "Do we cut on Friday?", noImages)
	} else {
		waitForText(t, tm, "Do we cut on Friday?")
	}
	tm.Send(runes("|"))
	return tm
}

// In a terminal that shows images a diagram of a type text can't draw is
// sent as a PNG and drawn over placeholder cells.
func TestDiagrams_DrawnAsImages(t *testing.T) {
	t.Parallel()
	term := newImageTerminal(t)
	tm := runDiagrams(t, &discussionGitHub{body: "States:\n\n" + stateDiagram}, term, config.Config{})
	waitForText(t, tm, imageCell)

	screen := quit(t, tm)
	view := ansi.Strip(screen)

	assert.Regexp(t, `48;2;0;43;54m\x1b\[38;2;[0-9;]+m`+imageCell, screen, "the theme's background shows through the picture")
	assert.Contains(t, view, imageCell)
	assert.NotContains(t, view, "stateDiagram", "its code is gone")
	assert.NotContains(t, view, noImages)
	sent := term.sent(t)
	assert.Contains(t, sent, "a=t,f=100,t=d,")
	assert.Contains(t, sent, "a=p,U=1,")
}

// Selected rows of a picture copy and quote its source, once, not the cells
// it is drawn over.
func TestDiagrams_SelectingOneTakesItsSource(t *testing.T) {
	t.Parallel()
	gh := &discussionGitHub{body: "States:\n\n" + stateDiagram + "\n\nDone."}
	tm := runDiagrams(t, gh, newImageTerminal(t), config.Config{})
	waitForText(t, tm, imageCell)
	for _, k := range []string{"g", "g", "l"} {
		tm.Send(runes(k))
	}
	waitForText(t, tm, "j k line")
	tm.Send(runes("V"))
	tm.Send(runes("G"))
	tm.Send(runes("y"))
	waitForText(t, tm, "copied")
	tm.Send(runes("V"))
	tm.Send(runes("k"))
	tm.Send(runes("k"))
	tm.Send(runes("c"))
	waitForText(t, tm, "comment · ¶418")

	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, ">   New --> Reading: open", "the quote is the source")
	gh.mu.Lock()
	defer gh.mu.Unlock()
	require.Len(t, gh.copied, 1)
	assert.True(t, strings.HasSuffix(gh.copied[0], "States:\n\n"+stateDiagram+"\n\nDone."), gh.copied[0])
}

// Without images, text draws what it can, and the corner says once why the
// rest shows as code. The reviewer who turned images off isn't told.
func TestDiagrams_WithoutImages(t *testing.T) {
	t.Parallel()
	off := false
	tests := []struct {
		name   string
		images *bool
		body   string
		want   []string
	}{
		{name: "a flowchart is text", body: "```mermaid\ngraph LR\nOrder --> Ship\n```", want: []string{"│ Order ├", "►│ Ship │"}},
		{name: "a state diagram is its code and why", body: stateDiagram, want: []string{"stateDiagram-v2", "mermaid not drawn: this type needs images"}},
		{name: "images are off", images: &off, body: "```mermaid\ngraph LR\nOrder --> Ship\n```", want: []string{"│ Order ├"}},
		{name: "there is no diagram", body: "Just words.", want: []string{"Just words."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm := runDiagrams(t, &discussionGitHub{body: tt.body}, nil, config.Config{Review: config.Review{Images: tt.images}})
			waitForText(t, tm, tt.want[0])

			view := ansi.Strip(quit(t, tm))

			for _, w := range tt.want {
				assert.Contains(t, view, w)
			}
			assert.NotContains(t, view, noImages, "the next key cleared it, and it isn't said again")
		})
	}
}

// A diagram with a mistake says where, and one text can draw still is.
func TestDiagrams_RefusedOnes(t *testing.T) {
	t.Parallel()
	tm := runDiagrams(t, &discussionGitHub{body: "```mermaid\npie\n  \"Dogs\" 3\n```\n\n```mermaid\ngraph LR\n  注文 --> Ship\n```"}, newImageTerminal(t), config.Config{})
	waitForAll(t, tm, "mermaid not drawn: laying the diagram out: Parse error on line 2", "►│ Ship │")
	quit(t, tm)
}

// Opening something else frees the pictures the last one showed.
func TestDiagrams_FreedByTheNextReview(t *testing.T) {
	t.Parallel()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(context.Background(), "h", "o/shop", []store.Pull{{
		Kind: store.KindDiscussion, Number: 418, Title: "Release plan for 4.2", Author: "dan", Category: "Q&A",
		Latest: "A2", Section: store.SectionWatching, Badge: "3 new", UpdatedAt: time.Now().Add(-time.Hour),
	}}))
	gh := &discussionGitHub{body: stateDiagram}
	client := gh.serve(t)
	r, err := diagramRenderer()
	require.NoError(t, err)
	term := newImageTerminal(t)
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, Graphics: term.Graphics, Diagrams: r,
		Forge: func(string) *forge.Client { return client },
	})
	tm.Send(tea.WindowSizeMsg{Width: 160, Height: 46})
	for range 2 {
		tm.Send(alt("1"))
		tm.Send(runes("4"))
		waitForText(t, tm, "¶ Release plan for 4.2")
		tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
		waitForText(t, tm, imageCell)
	}
	quit(t, tm)

	sent := term.sent(t)
	assert.Equal(t, 2, strings.Count(sent, "a=p,U=1,"), "drawn once each time it opens")
	assert.Equal(t, 1, strings.Count(sent, "a=d,d=I,"), "the first one is freed")
}
