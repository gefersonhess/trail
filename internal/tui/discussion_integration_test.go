//go:build integration

package tui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

// releasePlan is discussion 418: dan's body and two threads. alice asked
// in A and bo and carol replied; erin asked in B. "me" wrote nothing yet.
const releasePlan = `{"data": {"viewer": {"login": "me"}, "repository": {"discussion": {
	"id": "D1", "number": 418, "title": "Release plan for 4.2", "url": "https://h/o/shop/discussions/418",
	"body": "We want **4.2** out before the freeze.", "closed": false, "locked": %LOCKED%,
	"createdAt": "2030-01-01T10:00:00Z", "updatedAt": "2030-01-02T10:00:00Z",
	"author": {"login": "dan"}, "category": {"name": "Q&A", "isAnswerable": true}, "labels": {"nodes": []},
	"comments": {"pageInfo": {"hasNextPage": false}, "nodes": [
		{"id": "A", "databaseId": 1, "url": "https://h/o/shop/discussions/418#A", "body": "Do we cut on Friday?",
		 "createdAt": "2030-01-01T11:00:00Z", "author": {"login": "alice"}, "isAnswer": %ANSWER%, "viewerCanMarkAsAnswer": true,
		 "replies": {"pageInfo": {"hasNextPage": false}, "nodes": [
			{"id": "A1", "databaseId": 2, "url": "https://h/o/shop/discussions/418#A1", "body": "Thursday works.", "createdAt": "2030-01-01T12:00:00Z", "author": {"login": "bo"}},
			{"id": "A2", "databaseId": 3, "url": "https://h/o/shop/discussions/418#A2", "body": "The migration misses Thursday.", "createdAt": "2030-01-01T13:00:00Z", "author": {"login": "carol"}}]}},
		{"id": "B", "databaseId": 4, "url": "https://h/o/shop/discussions/418#B", "body": "Who writes the changelog?",
		 "createdAt": "2030-01-01T14:00:00Z", "author": {"login": "erin"}, "isAnswer": true,
		 "replies": {"pageInfo": {"hasNextPage": false}, "nodes": []}}
	]}
}}}}`

// discussionGitHub answers discussion reads with releasePlan, and records
// the comments the app posts and what it copies.
type discussionGitHub struct {
	locked bool
	// body replaces the discussion's body when set.
	body   string
	mu     sync.Mutex
	posted []map[string]any
	copied []string
	answer bool
}

func (g *discussionGitHub) serve(t *testing.T) *forge.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		assert.NoError(t, json.Unmarshal(data, &req))
		if strings.Contains(req.Query, "addDiscussionComment") {
			g.mu.Lock()
			g.posted = append(g.posted, req.Variables)
			g.mu.Unlock()
			_, _ = io.WriteString(w, `{"data": {"addDiscussionComment": {"comment": {"url": "https://h/o/shop/discussions/418#new"}}}}`)
			return
		}
		if strings.Contains(req.Query, "arkDiscussionCommentAsAnswer") {
			g.mu.Lock()
			g.answer = !g.answer
			g.mu.Unlock()
			_, _ = io.WriteString(w, `{"data": {}}`)
			return
		}
		locked := "false"
		if g.locked {
			locked = "true"
		}
		g.mu.Lock()
		answer := strings.NewReplacer("%LOCKED%", locked, "%ANSWER%", strconv.FormatBool(g.answer)).Replace(releasePlan)
		g.mu.Unlock()
		if g.body != "" {
			quoted, err := json.Marshal(g.body)
			assert.NoError(t, err)
			answer = strings.Replace(answer, `"We want **4.2** out before the freeze."`, string(quoted), 1)
		}
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return forge.New(forge.Endpoints{REST: srv.URL, GraphQL: srv.URL + "/graphql"},
		func(context.Context) (string, error) { return "token", nil }, srv.Client())
}

func (g *discussionGitHub) posts() []map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]map[string]any(nil), g.posted...)
}

func (g *discussionGitHub) copy(_ context.Context, text string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.copied = append(g.copied, text)
	return nil
}

// runDiscussion opens discussion 418 against gh, with a store that has drafts,
// and waits for its first thread.
func runDiscussion(t *testing.T, gh *discussionGitHub, drafts ...store.Comment) (*teatest.TestModel, *store.Store) {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.SaveReviewState(context.Background(), store.DiscussionKey("h", "o/shop", 418), store.ReviewState{Comments: drafts}))
	client := gh.serve(t)
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review:    &tui.Review{Discussion: &tui.DiscussionRef{Host: "h", Repo: "o/shop", Number: 418}},
		Forge:     func(string) *forge.Client { return client },
		Clipboard: gh.copy,
	})
	waitForText(t, tm, "Do we cut on Friday?")
	return tm, db
}

// The rail lists the threads, new first, and the first new one shows
// beside it with every comment marked new.
func TestDiscussion_RailAndThread(t *testing.T) {
	t.Parallel()
	tm, _ := runDiscussion(t, &discussionGitHub{})

	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "¶418 Release plan for 4.2", "the header names the discussion")
	assert.Contains(t, view, "new (2)", "nothing was read yet")
	assert.Contains(t, view, "▸ alice · Do we cut")
	assert.Contains(t, view, "carol · Jan 1 10:00 · new")
	assert.Contains(t, view, "The migration misses Thursday.")
}

// On a wide window the body stays beside the thread, rendered as Markdown;
// j switches only the thread.
func TestDiscussion_WideShowsTheBodyBesideTheThread(t *testing.T) {
	t.Parallel()
	tm, _ := runDiscussion(t, &discussionGitHub{})
	tm.Send(tea.WindowSizeMsg{Width: 160, Height: 40})
	waitForText(t, tm, "We want 4.2 out before the freeze.")
	tm.Send(runes("j"))
	waitForText(t, tm, "Who writes the changelog?")

	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "We want 4.2 out before the freeze.", "the body is still there")
	assert.Contains(t, view, "✓ answered by erin")
	assert.NotContains(t, view, "The migration misses Thursday.", "the other thread left")
}

// Reading a thread is kept, so the next open finds it read.
func TestDiscussion_ReadingIsKept(t *testing.T) {
	t.Parallel()
	tm, db := runDiscussion(t, &discussionGitHub{})
	tm.Send(runes("j"))
	waitForText(t, tm, "Who writes the changelog?")
	quit(t, tm)

	require.Eventually(t, func() bool {
		st, err := db.ReviewState(context.Background(), store.DiscussionKey("h", "o/shop", 418))
		return err == nil && st.Read["A"] == "A2" && st.Read["B"] == "B"
	}, waitFor, 50*time.Millisecond)
}

// A reply to a reply goes under the thread's first comment and names whom
// it answers; a new comment has no parent. S posts both, in order.
func TestDiscussion_ReplyCommentAndSend(t *testing.T) {
	t.Parallel()
	gh := &discussionGitHub{}
	tm, db := runDiscussion(t, gh)
	tm.Send(runes("l"))
	waitForText(t, tm, "▸ alice · Jan 1")
	tm.Send(runes("G"))
	tm.Send(runes("r"))
	waitForText(t, tm, "reply · Do we cut on Friday?")
	tm.Type("Then 4.2.1 it is.")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "● you · reply · not sent")
	tm.Send(runes("c"))
	waitForText(t, tm, "comment · ¶418")
	tm.Type("Thanks all.")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	tm.Send(runes("h"))
	tm.Send(runes("S"))
	waitForText(t, tm, "posted 2 comments")
	quit(t, tm)

	posts := gh.posts()
	require.Len(t, posts, 2)
	assert.Equal(t, "A", posts[0]["replyTo"], "GitHub nests replies under the first comment")
	assert.Equal(t, "@carol Then 4.2.1 it is.", posts[0]["body"])
	assert.Nil(t, posts[1]["replyTo"])
	assert.Equal(t, "Thanks all.", posts[1]["body"])
	assert.Equal(t, "D1", posts[1]["discussion"])
	st, err := db.ReviewState(context.Background(), store.DiscussionKey("h", "o/shop", 418))
	require.NoError(t, err)
	for _, c := range st.Comments {
		assert.True(t, c.Sent, "%q was posted", c.Body)
	}
}

// Y copies the link of the comment under the cursor in a discussion too.
func TestDiscussion_TheAgentsSuggestionGoesOutOnceItIsEdited(t *testing.T) {
	t.Parallel()
	gh := &discussionGitHub{}
	tm, _ := runDiscussion(t, gh, store.Comment{ID: "1", Kind: store.KindNote, ReplyTo: "A:A", Body: "Thursday, then.", Suggested: true, Unselected: true})
	tm.Send(runes("S"))
	waitForText(t, tm, "no drafts to send")
	tm.Send(runes("e"))
	waitForText(t, tm, "your draft")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "● you · reply")
	tm.Send(runes("S"))
	waitForText(t, tm, "posted 1 comment")
	quit(t, tm)

	posts := gh.posts()
	require.Len(t, posts, 1)
	assert.Equal(t, "Thursday, then.", posts[0]["body"])
}

func TestDiscussion_MarksTheAnswer(t *testing.T) {
	t.Parallel()
	tm, _ := runDiscussion(t, &discussionGitHub{})
	tm.Send(runes("x"))
	waitForText(t, tm, "✓ answer")
	quit(t, tm)
}

func TestDiscussion_CopiesACommentsLink(t *testing.T) {
	t.Parallel()
	gh := &discussionGitHub{}
	tm, _ := runDiscussion(t, gh)
	tm.Send(runes("l"))
	waitForText(t, tm, "▸ alice · Jan 1")
	tm.Send(runes("G"))
	tm.Send(runes("Y"))
	waitForText(t, tm, "copied carol's link")
	quit(t, tm)

	gh.mu.Lock()
	defer gh.mu.Unlock()
	assert.Equal(t, []string{"https://h/o/shop/discussions/418#A2"}, gh.copied)
}

// A locked discussion takes no comments, and says so.
func TestDiscussion_LockedTakesNoComments(t *testing.T) {
	t.Parallel()
	tm, _ := runDiscussion(t, &discussionGitHub{locked: true})
	tm.Send(runes("r"))
	waitForText(t, tm, "the discussion is locked")

	view := ansi.Strip(quit(t, tm))

	assert.NotContains(t, view, "reply · Do we cut on Friday?")
}

// ]n goes to the next thread with comments still unread.
func TestDiscussion_NextNew(t *testing.T) {
	t.Parallel()
	tm, _ := runDiscussion(t, &discussionGitHub{})
	tm.Send(runes("]"))
	tm.Send(runes("n"))
	waitForText(t, tm, "▸ erin · Who writes")
	quit(t, tm)
}

// In the inbox a discussion is a row marked ¶; ⏎ opens it.
func TestInbox_OpensADiscussion(t *testing.T) {
	t.Parallel()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(context.Background(), "h", "o/shop", []store.Pull{{
		Kind: store.KindDiscussion, Number: 418, Title: "Release plan for 4.2", Author: "dan", Category: "Q&A",
		Latest: "A2", Section: store.SectionWatching, Badge: "3 new", UpdatedAt: time.Now().Add(-time.Hour),
	}}))
	gh := &discussionGitHub{}
	client := gh.serve(t)
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Forge: func(string) *forge.Client { return client },
	})
	tm.Send(runes("4"))
	waitForText(t, tm, "¶ Release plan for 4.2")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "Do we cut on Friday?")
	quit(t, tm)

	require.Eventually(t, func() bool {
		p, err := db.Pull(context.Background(), "h", "o/shop", 418)
		return err == nil && p.SeenHead == "A2"
	}, waitFor, 50*time.Millisecond, "opening it marks its newest comment seen")
}

// longBody is a body taller than the screen, numbered so a test can tell
// how far it scrolled.
func longBody() string {
	var b strings.Builder
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&b, "Paragraph %02d of the plan.\n\n", i)
	}
	return b.String()
}

// l on the overview moves into the body, where G takes the cursor to its
// end and esc goes back to the rail.
func TestDiscussion_LMovesIntoTheBody(t *testing.T) {
	t.Parallel()
	tm, _ := runDiscussion(t, &discussionGitHub{body: longBody()})
	tm.Send(runes("g"))
	tm.Send(runes("g"))
	tm.Send(runes("l"))
	waitForText(t, tm, "j k line")
	tm.Send(runes("G"))
	waitForText(t, tm, "▸ Paragraph 60")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	tm.Send(runes("j"))
	view := ansi.Strip(quit(t, tm))

	assert.NotContains(t, view, "Paragraph 01", "the body stayed scrolled")
	assert.Contains(t, view, "▸ alice · Do we cut", "back on the rail, j moves the cursor again")
}

// | hides the thread beside the body and shows it again.
func TestDiscussion_PipeHidesTheThread(t *testing.T) {
	t.Parallel()
	tm, _ := runDiscussion(t, &discussionGitHub{})
	tm.Send(tea.WindowSizeMsg{Width: 160, Height: 40})
	waitForText(t, tm, "We want 4.2 out before the freeze.")
	tm.Send(runes("|"))

	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "We want 4.2 out before the freeze.", "the body stays")
	assert.NotContains(t, view, "The migration misses Thursday.", "the thread is hidden")
}

// < and > move the line between the body and the thread, and = puts it
// back.
func TestDiscussion_ResizesTheBodyBesideTheThread(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		keys string
		// want is the body's box top, cut where the thread's box starts.
		want int
	}{
		{name: "default", keys: "", want: 47},
		{name: "wider", keys: ">>", want: 59},
		{name: "narrower", keys: "<<", want: 35},
		{name: "reset", keys: ">>=", want: 47},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm, _ := runDiscussion(t, &discussionGitHub{})
			tm.Send(tea.WindowSizeMsg{Width: 160, Height: 40})
			waitForText(t, tm, "We want 4.2 out before the freeze.")
			for _, k := range tt.keys {
				tm.Send(runes(string(k)))
			}

			view := ansi.Strip(quit(t, tm))

			assert.Equal(t, tt.want, bodyBoxWidth(view))
		})
	}
}

// bodyBoxWidth is the width of the box titled with the discussion's name.
func bodyBoxWidth(view string) int {
	for _, line := range strings.Split(view, "\n") {
		if _, after, ok := strings.Cut(line, "╭─ Release plan for 4.2 "); ok {
			end, _, _ := strings.Cut(after, "╮")
			return len([]rune("╭─ Release plan for 4.2 "+end)) + 1
		}
	}
	return 0
}

// tab goes from the rail to the body to the thread and back to the rail.
func TestDiscussion_TabCyclesTheBoxes(t *testing.T) {
	t.Parallel()
	tm, _ := runDiscussion(t, &discussionGitHub{})
	tm.Send(tea.KeyMsg{Type: tea.KeyTab})
	waitForText(t, tm, "j k line")
	tm.Send(tea.KeyMsg{Type: tea.KeyTab})
	waitForText(t, tm, "▸ alice · Jan 1")
	tm.Send(tea.KeyMsg{Type: tea.KeyTab})
	waitForText(t, tm, "]n next new")
	quit(t, tm)
}

// In the body, V selects lines: y copies them, and c starts a new
// top-level comment that quotes them, which S posts.
func TestDiscussion_QuotesTheBodyInANewComment(t *testing.T) {
	t.Parallel()
	gh := &discussionGitHub{body: "We want 4.2 out before the freeze.\n\nThe migration can wait."}
	tm, _ := runDiscussion(t, gh)
	tm.Send(runes("g"))
	tm.Send(runes("g"))
	tm.Send(runes("l"))
	waitForText(t, tm, "j k line")
	for range 3 {
		tm.Send(runes("j"))
	}
	waitForText(t, tm, "▸ We want 4.2 out")
	tm.Send(runes("V"))
	tm.Send(runes("j"))
	tm.Send(runes("j"))
	waitForText(t, tm, "3 lines selected")
	tm.Send(runes("y"))
	waitForText(t, tm, "copied 3 lines")
	tm.Send(runes("V"))
	waitForText(t, tm, "1 line selected")
	tm.Send(runes("c"))
	waitForText(t, tm, "> The migration can wait.")
	tm.Type("Should it be its own thread?")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "● you · comment · not sent")
	tm.Send(runes("S"))
	waitForText(t, tm, "posted 1 comment")
	quit(t, tm)

	gh.mu.Lock()
	copied := append([]string(nil), gh.copied...)
	gh.mu.Unlock()
	assert.Equal(t, []string{"We want 4.2 out before the freeze.\n\nThe migration can wait."}, copied)
	posts := gh.posts()
	require.Len(t, posts, 1)
	assert.Nil(t, posts[0]["replyTo"], "a new thread")
	assert.Equal(t, "> The migration can wait.\n\nShould it be its own thread?", posts[0]["body"])
}

// esc drops the body's selection first, then goes back to the rail.
func TestDiscussion_EscDropsTheBodySelectionFirst(t *testing.T) {
	t.Parallel()
	tm, _ := runDiscussion(t, &discussionGitHub{})
	tm.Send(runes("g"))
	tm.Send(runes("g"))
	tm.Send(runes("l"))
	waitForText(t, tm, "j k line")
	tm.Send(runes("V"))
	waitForText(t, tm, "1 line selected")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	waitForText(t, tm, "▸ dan · Q&A")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	waitForText(t, tm, "]n next new")
	quit(t, tm)
}
