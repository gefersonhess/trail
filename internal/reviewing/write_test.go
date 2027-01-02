package reviewing_test

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

// github is a host with one pull request of one thread. It takes what is
// posted, and lose has it do so without saying it did.
type github struct {
	mu      sync.Mutex
	posts   []string
	reviews []string
	lose    bool
	refuse  string
	hold    chan struct{}
}

func (g *github) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.URL.Path == "/graphql" && strings.Contains(string(body), "mutation") {
		g.posts = append(g.posts, "resolve")
		_, _ = io.WriteString(w, `{"data":{}}`)
		return
	}
	if r.URL.Path == "/graphql" {
		_, _ = fmt.Fprintf(w, `{"data":{"viewer":{"login":"ana"},"repository":{"pullRequest":{"number":12,"title":"Tax","state":"OPEN","headRefOid":"h",
			"reviews":{"nodes":[%s]},
			"reviewThreads":{"nodes":[{"id":"T1","path":"a.go","line":2,"comments":{"nodes":[{"databaseId":77,"author":{"login":"bo"},"body":"why?"}]}}]}}}}}`,
			strings.Join(g.reviews, ","))
		return
	}
	what := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	if g.refuse == what {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	if g.hold != nil {
		<-g.hold
	}
	g.posts = append(g.posts, what+" "+string(body))
	if what == "reviews" {
		g.reviews = append(g.reviews, fmt.Sprintf(`{"author":{"login":"ana"},"state":"COMMENTED","submittedAt":%q,"commit":{"oid":"h"}}`, time.Now().Format(time.RFC3339)))
	}
	if g.lose {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	_, _ = io.WriteString(w, `{"html_url":"https://ghe.test/r/1"}`)
}

func (g *github) posted() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.posts)
}

// server answers a review of a.go, whose lines are text.
func server(t *testing.T, text []string) (io.Reader, io.WriteCloser) {
	t.Helper()
	in, toServer := io.Pipe()
	fromServer, out := io.Pipe()
	var rows []protocol.DiffRow
	for i := range text {
		rows = append(rows, protocol.DiffRow{New: i + 1})
	}
	diff, err := json.Marshal(protocol.FileDiffResult{Engine: protocol.EngineLine, OldLines: []string{"gone"}, NewLines: text, Rows: rows})
	require.NoError(t, err)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = out.Close() }()
		for lines := bufio.NewScanner(in); lines.Scan(); {
			var req struct {
				ID     int64
				Method string
				Params struct{ Base, Head string }
			}
			if json.Unmarshal(lines.Bytes(), &req) != nil {
				return
			}
			opened := protocol.Commits{Base: cmp.Or(req.Params.Base, "b"), Head: cmp.Or(req.Params.Head, "h"), MergeBase: "m"}
			answer := map[string]string{
				protocol.MethodReviewOpen: `{"review":"r` + opened.Head + `","commits":{"base":"` + opened.Base + `","head":"` + opened.Head + `","mergeBase":"m"},
					"files":[{"path":"a.go","status":"modified","hunks":["h1"]}],"hunks":[{"id":"h1","path":"a.go","old":{"start":1,"count":1},"new":{"start":1,"count":3}}],"nodes":[],"ignored":[]}`,
				protocol.MethodReviewFileDiff: string(diff),
				protocol.MethodReviewImage:    `{"format":"png","data":"aGk=","width":1,"height":1}`,
				protocol.MethodReviewCommits: `{"commits":[{"id":"c1","subject":"first"},{"id":"c2","subject":"second"},
					{"id":"c3","subject":"Merge branch 'main'","merge":true}]}`,
			}[req.Method]
			if answer == "" {
				answer = "{}"
			}
			line := strings.Join(strings.Fields(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":`, req.ID)), " ") + strings.ReplaceAll(answer, "\n", " ") + "}\n"
			if _, err := io.WriteString(out, line); err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { <-done })
	return fromServer, toServer
}

type drafts struct {
	Drafts []struct {
		ID, Path, Body, Kind, Thread string
		Line, EndLine                int
		Adrift                       bool
	}
	Verdict, Body string
	Reviewed      bool
}

// reviewer is a page with a review of the pull request open.
type reviewer struct {
	*reviewing.Session
	store *store.Store
	mu    sync.Mutex
	parts map[string]json.RawMessage
}

var key = store.PullKey("ghe.test", "acme/shop", 12)

func review(t *testing.T, gh *github, text []string, before store.ReviewState, with ...func(*reviewing.SessionOptions)) *reviewer {
	t.Helper()
	srv := httptest.NewServer(gh)
	t.Cleanup(srv.Close)
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.SaveReviewState(t.Context(), key, before))

	ctx, stop := context.WithCancel(context.Background())
	r, w := server(t, text)
	conn := reviewing.Dial(ctx, r, w)
	page := &reviewer{store: db, parts: map[string]json.RawMessage{}}
	opts := reviewing.SessionOptions{
		Pull:  &protocol.PullRequest{Host: "ghe.test", Repo: "acme/shop", Number: 12},
		Store: db,
		Forge: forge.New(forge.Endpoints{REST: srv.URL, GraphQL: srv.URL + "/graphql"}, func(context.Context) (string, error) { return "t", nil }, srv.Client()),
		Tell: func(part string, value json.RawMessage) {
			page.mu.Lock()
			defer page.mu.Unlock()
			page.parts[part] = value
		},
	}
	for _, change := range with {
		change(&opts)
	}
	page.Session = reviewing.NewSession(conn, opts)
	done := make(chan error, 1)
	go func() { done <- page.Run(ctx) }()
	t.Cleanup(func() {
		stop()
		assert.NoError(t, <-done)
		assert.NoError(t, conn.Close())
	})
	require.Eventually(t, func() bool { return page.part("threads") != "" && page.part("drafts") != "" }, 5*time.Second, 5*time.Millisecond)
	return page
}

func (r *reviewer) part(name string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.parts[name])
}

func (r *reviewer) drafts(t *testing.T) drafts {
	t.Helper()
	var out drafts
	require.NoError(t, json.Unmarshal([]byte(r.part("drafts")), &out))
	return out
}

func (r *reviewer) ask(t *testing.T, method, params string) error {
	t.Helper()
	_, err := r.Ask(t.Context(), method, json.RawMessage(params))
	return err
}

var file = []string{"package a", "", "func A() {}"}

const onA = `{"path":"a.go","side":"head","line":3,"kind":"nit","body":"short name"}`

func TestSession_Send(t *testing.T) {
	t.Parallel()
	gh := &github{}
	page := review(t, gh, file, store.ReviewState{})
	require.NoError(t, page.ask(t, "draft", onA))
	require.NoError(t, page.ask(t, "draft", `{"thread":"T1","kind":"note","body":"because"}`))
	require.NoError(t, page.ask(t, "summary", `{"verdict":"approve","body":"Nice"}`))
	require.Len(t, page.drafts(t).Drafts, 2)
	require.Empty(t, gh.posted(), "nothing goes out before they send it")

	require.NoError(t, page.ask(t, "send", `{}`))

	posts := gh.posted()
	require.Len(t, posts, 2)
	assert.Equal(t, `replies {"body":"because"}`, posts[0])
	assert.Contains(t, posts[1], `"event":"APPROVE"`)
	assert.Contains(t, posts[1], `"body":"**nit**: short name"`)
	after := page.drafts(t)
	assert.Empty(t, after.Drafts)
	assert.True(t, after.Reviewed)
	require.ErrorContains(t, page.ask(t, "send", `{}`), "nothing to send")
	assert.Len(t, gh.posted(), 2, "a second send posts nothing")
}

func TestSession_SendsOnce(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		gh   *github
		then func(t *testing.T, page *reviewer, gh *github)
	}{
		{name: "when GitHub took it without an answer", gh: &github{lose: true}, then: func(t *testing.T, page *reviewer, gh *github) {
			t.Helper()
			require.NoError(t, page.ask(t, "send", `{}`))
			assert.Empty(t, page.drafts(t).Drafts)
			assert.Len(t, gh.posted(), 1)
		}},
		{name: "after GitHub refused it", gh: &github{refuse: "reviews"}, then: func(t *testing.T, page *reviewer, gh *github) {
			t.Helper()
			require.Error(t, page.ask(t, "send", `{}`))
			assert.Len(t, page.drafts(t).Drafts, 1, "a failure loses no draft")
			gh.mu.Lock()
			gh.refuse = ""
			gh.mu.Unlock()
			require.NoError(t, page.ask(t, "send", `{}`))
			assert.Len(t, gh.posted(), 1)
		}},
		{name: "when asked twice at once", gh: &github{hold: make(chan struct{})}, then: func(t *testing.T, page *reviewer, gh *github) {
			t.Helper()
			first := make(chan error, 1)
			go func() {
				_, err := page.Ask(context.Background(), "send", json.RawMessage(`{}`))
				first <- err
			}()
			require.Eventually(t, func() bool { return strings.Contains(page.part("drafts"), `"sending":true`) }, 5*time.Second, time.Millisecond)
			require.ErrorContains(t, page.ask(t, "send", `{}`), "wait for GitHub")
			close(gh.hold)
			require.NoError(t, <-first)
			assert.Len(t, gh.posted(), 1)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			page := review(t, tt.gh, file, store.ReviewState{})
			require.NoError(t, page.ask(t, "draft", onA))
			tt.then(t, page, tt.gh)
		})
	}
}

func TestSession_Post(t *testing.T) {
	t.Parallel()
	gh := &github{}
	page := review(t, gh, file, store.ReviewState{})
	require.NoError(t, page.ask(t, "post", onA))
	require.NoError(t, page.ask(t, "post", `{"thread":"T1","kind":"note","body":"done","resolve":true}`))

	posts := gh.posted()
	require.Len(t, posts, 3)
	assert.Contains(t, posts[0], `comments {"body":"**nit**: short name","commit_id":"h"`)
	assert.Equal(t, `replies {"body":"done"}`, posts[1])
	assert.Equal(t, "resolve", posts[2])
	assert.Empty(t, page.drafts(t).Drafts)
	require.Error(t, page.ask(t, "resolve", `{"thread":"T9","resolved":true}`))
}

func TestSession_TellsTheInboxWhatWasLookedAt(t *testing.T) {
	t.Parallel()
	page := review(t, &github{}, file, store.ReviewState{}, func(o *reviewing.SessionOptions) {
		require.NoError(t, o.Store.PutPulls(t.Context(), "ghe.test", "acme/shop", []store.Pull{{Number: 12}}))
	})
	pull, err := page.store.Pull(t.Context(), "ghe.test", "acme/shop", 12)
	require.NoError(t, err)
	assert.Equal(t, "h", pull.SeenHead)
}

func TestSession_DraftsFollowTheirLine(t *testing.T) {
	t.Parallel()
	page := review(t, &github{}, []string{"package a", "", "// A does nothing.", "func A() {}"}, store.ReviewState{Comments: []store.Comment{
		{ID: "moved", Path: "a.go", Side: store.SideHead, Line: 3, Anchor: "func A() {}", Kind: store.KindNit, Body: "x"},
		{ID: "gone", Path: "a.go", Side: store.SideHead, Line: 1, Anchor: "func B() {}", Kind: store.KindNit, Body: "y"},
	}})
	require.Eventually(t, func() bool { return strings.Contains(page.part("drafts"), `"adrift":true`) }, 5*time.Second, 5*time.Millisecond)
	got := page.drafts(t).Drafts
	require.Len(t, got, 2)
	assert.Equal(t, 4, got[0].Line)
	assert.True(t, got[1].Adrift)
}

func TestSession_ChangesADraft(t *testing.T) {
	t.Parallel()
	page := review(t, &github{}, file, store.ReviewState{})
	require.NoError(t, page.ask(t, "draft", `{"path":"a.go","side":"head","line":1,"endLine":3,"kind":"blocking","body":"one"}`))
	first := page.drafts(t).Drafts[0]
	assert.Equal(t, 3, first.EndLine)
	require.NoError(t, page.ask(t, "draft", `{"id":"`+first.ID+`","kind":"question","body":"two"}`))
	got := page.drafts(t).Drafts
	require.Len(t, got, 1)
	assert.Equal(t, []any{"two", "question", 1, 3}, []any{got[0].Body, got[0].Kind, got[0].Line, got[0].EndLine})
	require.NoError(t, page.ask(t, "markdown", `{}`))
	require.Error(t, page.ask(t, "draft", `{"path":"a.go","side":"head","line":9,"kind":"nit","body":"past the end"}`))
	require.Error(t, page.ask(t, "draft", `{"path":"a.go","side":"head","line":1,"kind":"nit","body":"  "}`))
	require.NoError(t, page.ask(t, "undraft", `{"ids":["`+first.ID+`"]}`))
	assert.Empty(t, page.drafts(t).Drafts)
}
