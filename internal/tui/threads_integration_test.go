//go:build integration

package tui_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/tui"
)

// fakeGitHub answers the pull request read with its threads, and records the
// replies and resolves the app posts.
type fakeGitHub struct {
	// extra are more threads, as GraphQL nodes, after the three of threadsPull.
	extra    string
	mu       sync.Mutex
	replies  []string
	resolves []string
	copied   []string
	// reviews are the bodies of the reviews submitted.
	reviews []string
	// comments are the bodies of the comments posted on their own.
	comments []string
	// refuse has GitHub fail a request, by its path and body.
	refuse func(path, body string) bool
	// mine makes the pull request the reviewer's own.
	mine bool
}

func (g *fakeGitHub) refuses(what func(path, body string) bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refuse = what
}

func (g *fakeGitHub) copy(_ context.Context, text string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.copied = append(g.copied, text)
	return nil
}

func (g *fakeGitHub) clipboard() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.copied...)
}

func (g *fakeGitHub) posted() (replies, resolves []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.replies...), append([]string(nil), g.resolves...)
}

const threadsPull = `{"data": {
	"viewer": {"login": "me"},
	"rateLimit": {"remaining": 5000, "resetAt": "2030-01-01T00:00:00Z"},
	"repository": {"pullRequest": {
		"number": 7, "title": "Tax", "url": "https://h/o/shop/pull/7",
		"author": {"login": "marta"}, "baseRefName": "main", "headRefName": "feature",
		"reviewThreads": {"nodes": [
			{"id": "T1", "isResolved": true, "isOutdated": false, "path": "shop.go", "line": 9,
			 "comments": {"nodes": [{"databaseId": 11, "author": {"login": "carol"}, "body": "rename Total", "createdAt": "2030-01-01T10:00:00Z"}]}},
			{"id": "T2", "isResolved": false, "isOutdated": false, "path": "shop.go", "line": 14,
			 "comments": {"nodes": [
				{"databaseId": 21, "url": "https://h/o/shop/pull/7#discussion_r21", "author": {"login": "alice"}, "body": "**question**: does the tax round down?", "createdAt": "2030-01-01T11:00:00Z"},
				{"databaseId": 22, "url": "https://h/o/shop/pull/7#discussion_r22", "author": {"login": "marta"}, "body": "yes, on purpose", "createdAt": "2030-01-01T12:00:00Z"}]}},
			{"id": "T3", "isResolved": false, "isOutdated": true, "path": "old.go", "line": null,
			 "comments": {"nodes": [{"databaseId": 31, "author": {"login": "bob"}, "body": "gone now", "createdAt": "2030-01-01T09:00:00Z"}]}}
		]}
	}}
}}`

func (g *fakeGitHub) serve(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(req.Body)
		assert.NoError(t, err)
		w.Header().Set("Content-Type", "application/json")
		g.mu.Lock()
		refused := g.refuse != nil && g.refuse(req.URL.Path, string(body))
		g.mu.Unlock()
		switch {
		case refused:
			http.Error(w, `{"message": "maintenance"}`, http.StatusBadGateway)
		case strings.HasSuffix(req.URL.Path, "/comments"):
			g.mu.Lock()
			g.comments = append(g.comments, string(body))
			g.mu.Unlock()
			_, _ = w.Write([]byte(`{}`))
		case strings.HasSuffix(req.URL.Path, "/replies"):
			var in struct {
				Body string `json:"body"`
			}
			assert.NoError(t, json.Unmarshal(body, &in))
			g.mu.Lock()
			g.replies = append(g.replies, req.URL.Path+" "+in.Body)
			g.mu.Unlock()
			_, _ = w.Write([]byte(`{}`))
		case strings.HasSuffix(req.URL.Path, "/reviews"):
			g.mu.Lock()
			g.reviews = append(g.reviews, string(body))
			g.mu.Unlock()
			_, _ = w.Write([]byte(`{}`))
		case strings.Contains(string(body), "resolveReviewThread"), strings.Contains(string(body), "unresolveReviewThread"):
			var in struct {
				Query     string            `json:"query"`
				Variables map[string]string `json:"variables"`
			}
			assert.NoError(t, json.Unmarshal(body, &in))
			what := "resolve "
			if strings.Contains(in.Query, "unresolveReviewThread") {
				what = "reopen "
			}
			g.mu.Lock()
			g.resolves = append(g.resolves, what+in.Variables["id"])
			g.mu.Unlock()
			_, _ = w.Write([]byte(`{"data": {}}`))
		default:
			pull := threadsPull
			if g.extra != "" {
				pull = strings.Replace(pull, "\n\t\t]}", ",\n"+g.extra+"\n\t\t]}", 1)
			}
			if g.mine {
				pull = strings.Replace(pull, `"login": "me"`, `"login": "marta"`, 1)
			}
			_, _ = w.Write([]byte(pull))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// runThreads opens the shop repository as pull request 7 against a fake
// GitHub and goes to the threads screen.
func runThreads(t *testing.T) (*teatest.TestModel, *fakeGitHub) {
	t.Helper()
	tm, gh := runPull(t, &fakeGitHub{})
	tm.Send(runes("T"))
	waitForText(t, tm, "1 resolved · open")
	return tm, gh
}

// runPull opens the shop repository as pull request 7 against gh, on the
// review workbench's overview.
func runPull(t *testing.T, gh *fakeGitHub) (*teatest.TestModel, *fakeGitHub) {
	t.Helper()
	repo := shopRepo(t)
	srv := gh.serve(t)
	client := forge.New(forge.Endpoints{REST: srv.URL, GraphQL: srv.URL + "/graphql"},
		func(context.Context) (string, error) { return "token", nil }, srv.Client())
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review:    &tui.Review{Repo: repo, Base: "main", Head: "feature", Pull: &tui.PullRef{Host: "h", Repo: "o/shop", Number: 7}},
		Forge:     func(string) *forge.Client { return client },
		Clipboard: gh.copy,
	})
	waitForText(t, tm, "unresolved threads")
	return tm, gh
}

// The pane opens on the threads still open, the ones waiting for the reviewer
// first, and says which are outdated.
func TestThreads_GroupsAndShowsTheConversation(t *testing.T) {
	t.Parallel()
	tm, _ := runThreads(t)

	view := ansi.Strip(quit(t, tm))

	open, outdated := strings.Index(view, "── ● WAITING ON YOU"), strings.Index(view, "◌ old.go")
	require.NotEqual(t, -1, open, view)
	require.NotEqual(t, -1, outdated, view)
	assert.Less(t, open, outdated, "the group's header comes first")
	assert.NotContains(t, view, "RESOLVED", "the pane starts on the open threads")
	assert.Contains(t, view, "does the tax round down?", "the first open thread's conversation shows")
	assert.Contains(t, view, "yes, on purpose")
}

// } and { jump between the groups.
func TestThreads_JumpsBetweenGroups(t *testing.T) {
	t.Parallel()
	tm, _ := runThreads(t)

	for range 3 {
		tm.Send(runes("f"))
	}
	waitForText(t, tm, "── ✓ RESOLVED")
	tm.Send(runes("}"))
	waitForText(t, tm, "· resolved ─")
	tm.Send(runes("{"))
	waitForText(t, tm, "shop.go:14 · open ─")
	quit(t, tm)
}

func TestThreads_OneBoxBesideTheRail(t *testing.T) {
	t.Parallel()
	tm, _ := runThreads(t)

	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "┏━ threads  1 open · 1 outdated · 1 resolved · open", "the list and the conversation are one focused box")
	assert.Contains(t, view, "─ shop.go:14 · open ─", "a rule names the thread above its conversation")
	assert.Contains(t, view, "#7 Tax › review › threads")
	assert.Contains(t, view, "⏎ open line · l read · r reply · x resolve · f filter · } { group · esc rail")
}

func TestThreads_EnterOpensTheLineAndEscComesBack(t *testing.T) {
	t.Parallel()
	tm, _ := runThreads(t)

	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	waitForText(t, tm, " threads  ⏎ open line")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "─ shop.go:14 · open ─", "the same thread is selected")
}

func TestThreads_NarrowShowsThePaneAlone(t *testing.T) {
	t.Parallel()
	tm, _ := runThreads(t)
	tm.Send(tea.WindowSizeMsg{Width: 70, Height: 40})
	waitForText(t, tm, "┏━ threads")

	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	waitForText(t, tm, "┏━ review")
	view := ansi.Strip(quit(t, tm))

	assert.NotContains(t, view, "┏━ threads", "one box at a time")
}

func TestSend_NoticeNamesTheVerdictAndCount(t *testing.T) {
	t.Parallel()
	tm, _ := runPull(t, &fakeGitHub{})
	waitForText(t, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	tm.Send(runes("cc"))
	waitForText(t, tm, "comment · shop.go")
	tm.Type("why")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	tm.Send(runes("S"))
	waitForText(t, tm, "1 of 1 comment")

	tm.Send(runes("v"))
	tm.Send(runes("S"))
	waitForText(t, tm, "sent · approve · 1 comment")
	view := ansi.Strip(quit(t, tm))

	assert.Regexp(t, `comments +0 to send`, view, "the rail's count drops")
}

func TestThreads_ReplyAndResolve(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		keys         []tea.KeyMsg
		notice       string
		wantReplies  []string
		wantResolves []string
	}{
		{
			name:        "ctrl+y posts the reply",
			keys:        []tea.KeyMsg{runes("r"), runes("on purpose, ok"), {Type: tea.KeyCtrlY}},
			notice:      "posted",
			wantReplies: []string{"/repos/o/shop/pulls/7/comments/21/replies on purpose, ok"},
		},
		{
			name:         "tab then ctrl+y replies and resolves",
			keys:         []tea.KeyMsg{runes("r"), {Type: tea.KeyTab}, runes("thanks"), {Type: tea.KeyCtrlY}},
			notice:       "replied and resolved the thread on shop.go:14",
			wantReplies:  []string{"/repos/o/shop/pulls/7/comments/21/replies thanks"},
			wantResolves: []string{"resolve T2"},
		},
		{
			name:         "x resolves and u reopens",
			keys:         []tea.KeyMsg{runes("x")},
			notice:       "resolved the thread on shop.go:14 · u undo",
			wantResolves: []string{"resolve T2"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm, gh := runThreads(t)

			for _, k := range tt.keys {
				tm.Send(k)
			}
			waitForText(t, tm, tt.notice)
			quit(t, tm)

			replies, resolves := gh.posted()
			assert.Equal(t, tt.wantReplies, replies)
			assert.Equal(t, tt.wantResolves, resolves)
		})
	}
}

// With every thread shown, the cursor follows a resolved thread into its
// group.
func TestThreads_CursorFollowsAResolvedThread(t *testing.T) {
	t.Parallel()
	tm, _ := runThreads(t)
	for range 3 {
		tm.Send(runes("f"))
	}
	waitForText(t, tm, "· all ━")

	tm.Send(runes("x"))
	waitForText(t, tm, "resolved the thread on shop.go:14")
	view := quit(t, tm)
	assert.Contains(t, view, "shop.go:14 · resolved", "the cursor follows the thread into the resolved group")
}

func TestThreads_UndoResolve(t *testing.T) {
	t.Parallel()
	tm, gh := runThreads(t)

	tm.Send(runes("x"))
	waitForText(t, tm, "resolved the thread on shop.go:14")
	tm.Send(runes("u"))
	waitForText(t, tm, "reopened the thread on shop.go:14")
	view := quit(t, tm)

	_, resolves := gh.posted()
	assert.Equal(t, []string{"resolve T2", "reopen T2"}, resolves)
	assert.Contains(t, view, "1 open · 1 outdated · 1 resolved")
}

// f goes from the open threads to the outdated ones, the resolved ones and
// all of them.
func TestThreads_Filter(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		presses int
		filter  string
		shown   []string
		hidden  []string
	}{
		{name: "open", presses: 0, filter: "· open ━", shown: []string{"● shop.go:14", "◌ old.go"}, hidden: []string{"RESOLVED"}},
		{name: "outdated", presses: 1, filter: "· outdated ━", shown: []string{"◌ old.go"}, hidden: []string{"● shop.go", "RESOLVED"}},
		{name: "resolved", presses: 2, filter: "· resolved ━", shown: []string{"── ✓ RESOLVED"}, hidden: []string{"WAITING", "◌ old.go"}},
		{name: "all", presses: 3, filter: "· all ━", shown: []string{"● shop.go:14", "◌ old.go", "── ✓ RESOLVED"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm, _ := runThreads(t)
			for range tt.presses {
				tm.Send(runes("f"))
			}
			if tt.presses > 0 {
				waitForText(t, tm, tt.filter)
			}
			view := ansi.Strip(quit(t, tm))
			for _, w := range tt.shown {
				assert.Contains(t, view, w)
			}
			for _, w := range tt.hidden {
				assert.NotContains(t, view, w)
			}
		})
	}
}

func TestThreads_OpensAnOutdatedThreadAtItsFile(t *testing.T) {
	t.Parallel()
	tm, _ := runThreads(t)

	tm.Send(runes("j"))
	waitForText(t, tm, "old.go · open · outdated")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "the thread is outdated")
	view := quit(t, tm)

	assert.Contains(t, view, "the thread is outdated", "the file's error doesn't hide why the thread opened at the top")
}

// With two threads on a line, r in the diff asks which one it answers.
func TestThreads_PicksAmongThreadsOnALine(t *testing.T) {
	t.Parallel()
	tm, gh := runPull(t, &fakeGitHub{extra: `{"id": "T4", "isResolved": false, "isOutdated": false, "path": "shop.go", "line": 14,
		"comments": {"nodes": [{"databaseId": 41, "author": {"login": "dan"}, "body": "and negative sums?", "createdAt": "2030-01-01T13:00:00Z"}]}}`})
	waitForText(t, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	tm.Send(runes("]t"))
	tm.Send(runes("x"))
	waitForText(t, tm, "which thread?")
	tm.Send(runes("negative"))
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "resolved the thread on shop.go:14")
	quit(t, tm)

	_, resolves := gh.posted()
	assert.Equal(t, []string{"resolve T4"}, resolves)
}

// Overview lists failing CI checks, and moving down into needs you previews
// the answered thread with its diff hunk so r replies in place.
func TestThreads_NeedsYouReplyAndFailingChecks(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	gh := &fakeGitHub{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(req.Body)
		assert.NoError(t, err)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(req.URL.Path, "/replies") {
			var in struct {
				Body string `json:"body"`
			}
			assert.NoError(t, json.Unmarshal(body, &in))
			gh.mu.Lock()
			gh.replies = append(gh.replies, req.URL.Path+" "+in.Body)
			gh.mu.Unlock()
			_, _ = w.Write([]byte(`{}`))
			return
		}
		withCheck := strings.Replace(threadsPull, `"reviewThreads":`, `"headCommit": {"nodes": [{"commit": {"statusCheckRollup": {`+
			`"state": "FAILURE", "contexts": {"nodes": [{"name": "golangci-lint", "conclusion": "FAILURE", "detailsUrl": "https://ci/lint"}]}}}}]}, "reviewThreads":`, 1)
		_, _ = w.Write([]byte(withCheck))
	}))
	t.Cleanup(srv.Close)
	client := forge.New(forge.Endpoints{REST: srv.URL, GraphQL: srv.URL + "/graphql"},
		func(context.Context) (string, error) { return "token", nil }, srv.Client())
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review:    &tui.Review{Repo: repo, Base: "main", Head: "feature", Pull: &tui.PullRef{Host: "h", Repo: "o/shop", Number: 7}},
		Forge:     func(string) *forge.Client { return client },
		Clipboard: gh.copy,
	})

	waitForText(t, tm, "✗ golangci-lint")
	tm.Send(runes("j"))
	waitForText(t, tm, "yes, on purpose")
	tm.Send(runes("r"))
	tm.Send(runes("makes sense"))
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlY})
	waitForText(t, tm, "posted")
	quit(t, tm)

	replies, _ := gh.posted()
	assert.Equal(t, []string{"/repos/o/shop/pulls/7/comments/21/replies makes sense"}, replies)
}

// An outdated thread in needs you says so in its preview before ⏎, and the
// preview names r and x while the rail has the focus.
func TestThreads_NeedsYouPreviewExplainsOutdated(t *testing.T) {
	t.Parallel()
	tm, _ := runPull(t, &fakeGitHub{})

	tm.Send(runes("j"))
	tm.Send(runes("j"))
	waitForText(t, tm, "this file was deleted or moved in a later commit")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "reply", "r shows on the preview while the rail has the focus")
	assert.Contains(t, view, "resolve")
	assert.Contains(t, view, "o GitHub", "a thread whose file is gone offers GitHub, not a file that isn't there")
}

// A warning shows in the corner, away from the header and the rail.
func TestThreads_NoticeShowsInThePane(t *testing.T) {
	t.Parallel()
	tm, _ := runPull(t, &fakeGitHub{})

	tm.Send(runes("j"))
	tm.Send(runes("j"))
	waitForText(t, tm, "this file was deleted or moved")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "⚠ old.go was deleted or moved in a later commit")
	view := ansi.Strip(quit(t, tm))

	header, _, _ := strings.Cut(view, "\n")
	assert.NotContains(t, header, "old.go was", "the notice is not in the header")
	for _, l := range strings.Split(view, "\n") {
		if strings.Contains(l, "⚠ old.go was") {
			assert.Greater(t, strings.Index(l, "⚠ old.go"), strings.Index(l, "needs you")+1, "the notice is in the right pane, beside the rail")
		}
	}
}

// A comment's time shows in the reviewer's own zone, not GitHub's UTC.
func TestThreads_TimesAreLocal(t *testing.T) {
	t.Parallel()
	tm, _ := runThreads(t)

	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "alice · Jan 1 08:00", "11:00 UTC is 08:00 at UTC-3, which TestMain sets")
}

// A thread under its line in the diff renders its comments as Markdown, as
// the threads pane does, with each author on a line of their own.
func TestThreads_InlineBoxRendersMarkdown(t *testing.T) {
	t.Parallel()
	tm, _ := runPull(t, &fakeGitHub{})
	waitForText(t, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "does the tax round down?")
	view := ansi.Strip(quit(t, tm))

	assert.NotContains(t, view, "**question**", "the kind prefix is Markdown, not text")
	assert.NotContains(t, view, "alice: ", "the author heads the comment rather than prefixing it")
	assert.Contains(t, view, "alice · Jan 1 08:00")
}

// A comment written on GitHub's web form ends its lines with "\r\n" and can
// hold a code block indented with tabs; the thread under its line in the
// diff draws it inside its box.
func TestThreads_InlineBoxKeepsCRLFCommentsInside(t *testing.T) {
	t.Parallel()
	tm, _ := runPull(t, &fakeGitHub{extra: `{"id": "T4", "isResolved": false, "isOutdated": false, "path": "shop.go", "line": 14,
		"comments": {"nodes": [{"databaseId": 41, "author": {"login": "dan"}, "createdAt": "2030-01-01T13:00:00Z",
		"body": "I looked closer at this.\r\n\r\n` + "```go" + `\r\nfunc f() {\r\n\treturn sum\r\n}\r\n` + "```" + `\r\n"}]}}`})
	waitForText(t, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "I looked closer at this.")
	view := quit(t, tm)

	assert.NotContains(t, view, "\r", "a carriage return sends the cursor back to the left edge")
	assert.NotContains(t, view, "\t", "a tab moves the cursor further than its counted width")
	for i, l := range strings.Split(view, "\n") {
		assert.LessOrEqual(t, ansi.StringWidth(l), 120, "line %d: %q", i, ansi.Strip(l))
	}
}

// l moves into the conversation; Y copies the link of the comment under the
// cursor, and gY the same link as Markdown.
func TestThreads_CopiesACommentsLink(t *testing.T) {
	t.Parallel()
	tm, gh := runThreads(t)
	tm.Send(runes("l"))
	waitForText(t, tm, "▸ alice")
	tm.Send(runes("Y"))
	waitForText(t, tm, "copied alice's link")
	tm.Send(runes("G"))
	tm.Send(runes("g"))
	tm.Send(runes("Y"))
	waitForText(t, tm, "copied marta's link")
	quit(t, tm)

	assert.Equal(t, []string{
		"https://h/o/shop/pull/7#discussion_r21",
		"[marta's comment](https://h/o/shop/pull/7#discussion_r22)",
	}, gh.clipboard())
}

// V selects lines of the conversation: y copies them, and r starts a reply
// that quotes them.
func TestThreads_SelectsLinesToCopyAndQuote(t *testing.T) {
	t.Parallel()
	tm, gh := runThreads(t)
	tm.Send(runes("l"))
	waitForText(t, tm, "▸ alice")
	tm.Send(runes("G"))
	tm.Send(runes("V"))
	waitForText(t, tm, "1 line selected")
	tm.Send(runes("y"))
	waitForText(t, tm, "copied 1 line")
	tm.Send(runes("V"))
	waitForText(t, tm, "1 line selected")
	tm.Send(runes("r"))
	waitForText(t, tm, "> yes, on purpose")
	view := ansi.Strip(quit(t, tm))

	assert.Equal(t, []string{"yes, on purpose"}, gh.clipboard())
	assert.Contains(t, view, "reply · shop.go:14")
}

// esc drops the selection first, then leaves the conversation for the list.
func TestThreads_EscLeavesTheConversationAStepAtATime(t *testing.T) {
	t.Parallel()
	tm, _ := runThreads(t)
	tm.Send(runes("l"))
	waitForText(t, tm, "▸ alice")
	tm.Send(runes("V"))
	waitForText(t, tm, "1 line selected")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	waitForText(t, tm, "▸ alice")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	tm.Send(runes("j"))
	view := ansi.Strip(quit(t, tm))

	assert.NotContains(t, view, "▸ alice", "the cursor left the conversation")
	assert.Contains(t, view, "▸ ◌ old.go", "j moves in the list again")
}
