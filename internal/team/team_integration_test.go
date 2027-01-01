//go:build integration

package team_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/server"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/team"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

// github is a host with one repository, acme/shop, and pull request 7, which
// it shows to the tokens in shows.
type github struct {
	url    string
	remote string

	mu     sync.Mutex
	shows  map[string]bool
	tokens []string
}

func newGitHub(t *testing.T, shows ...string) *github {
	t.Helper()
	g := &github{remote: t.TempDir(), shows: map[string]bool{}}
	for _, token := range shows {
		g.shows[token] = true
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", g.remote, "-c", "user.email=t@e", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
	}
	git("init", "-q", "-b", "main")
	git("config", "uploadpack.allowAnySHA1InWant", "true")
	require.NoError(t, os.WriteFile(filepath.Join(g.remote, "notes.txt"), []byte("one\n"), 0o600))
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "--detach")
	g.push(t, "two\n")
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	g.url = srv.URL
	return g
}

// push moves pull request 7 on.
func (g *github) push(t *testing.T, text string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(g.remote, "notes.txt"), []byte(text), 0o600))
	for _, args := range [][]string{{"commit", "-q", "-am", "change"}, {"update-ref", "refs/pull/7/head", "HEAD"}} {
		cmd := exec.Command("git", append([]string{"-C", g.remote, "-c", "user.email=t@e", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
	}
}

func (g *github) rev(ref string) string {
	out, _ := exec.Command("git", "-C", g.remote, "rev-parse", ref).Output()
	return strings.TrimSpace(string(out))
}

func (g *github) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	body, _ := io.ReadAll(r.Body)
	g.mu.Lock()
	g.tokens = append(g.tokens, token)
	shown := g.shows[token]
	g.mu.Unlock()
	if !shown {
		_, _ = io.WriteString(w, `{"data":{"repository":null},"errors":[{"type":"NOT_FOUND","message":"Could not resolve to a Repository"}]}`)
		return
	}
	pull := fmt.Sprintf(`{"number":7,"title":"Two notes","url":"https://github.test/acme/shop/pull/7","author":{"login":"marta"},"reviewRequests":{"nodes":[{"requestedReviewer":{"login":"ana"}}]},
		"updatedAt":"2026-12-25T08:00:00Z","baseRefName":"main","headRefName":"x","baseRefOid":%q,"headRefOid":%q}`, g.rev("main"), g.rev("refs/pull/7/head"))
	repository := `{"pullRequests":{"nodes":[` + pull + `]}}`
	if strings.Contains(string(body), `"number":9`) {
		repository = `{"discussion":{"id":"D9","number":9,"title":"Which notes?"}}`
	} else if strings.Contains(string(body), `"number":7`) {
		repository = `{"pullRequest":` + pull + `}`
	}
	_, _ = io.WriteString(w, `{"data":{"viewer":{"login":"ana"},"rateLimit":{"remaining":4000,"resetAt":"2026-12-25T10:00:00Z"},"repository":`+repository+`}}`)
}

func (g *github) show(token string, shown bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.shows[token] = shown
}

func (g *github) asked() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string{}, g.tokens...)
}

func newTeam(t *testing.T, g *github, cfg server.Config) *team.Team {
	t.Helper()
	cfg.Version = "test"
	people := team.New(context.Background(), team.Config{
		Dir: t.TempDir(), Hosts: []string{"github.test"}, Server: cfg,
		Endpoints: func(string) forge.Endpoints { return forge.Endpoints{REST: g.url, GraphQL: g.url} },
		Remote:    func(string, string) string { return g.remote },
	})
	t.Cleanup(func() { people.Close(context.Background()) })
	return people
}

func join(t *testing.T, people *team.Team, name, token string) *team.Person {
	t.Helper()
	tokens := map[string]string{}
	if token != "" {
		tokens["github.test"] = token
	}
	p, err := people.Join(context.Background(), name, tokens)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, p.Leave()) })
	return p
}

// ask runs a whole session: initialize, then each request, and returns the
// last answer.
type session struct {
	in      *io.PipeWriter
	answers *bufio.Reader
	id      int
}

type answer struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func serve(t *testing.T, p *team.Person) *session {
	t.Helper()
	inReader, in := io.Pipe()
	outReader, out := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := p.Serve(context.Background(), inReader, out, "")
		_ = out.Close()
		done <- err
	}()
	s := &session{in: in, answers: bufio.NewReader(outReader)}
	t.Cleanup(func() {
		assert.NoError(t, in.Close())
		_, _ = io.Copy(io.Discard, s.answers)
		assert.NoError(t, <-done)
	})
	require.Nil(t, s.ask(t, "initialize", `{"protocolVersion":"1.0","client":{"name":"t","version":"0"}}`).Error)
	return s
}

func (s *session) ask(t *testing.T, method, params string) answer {
	t.Helper()
	s.id++
	_, err := fmt.Fprintf(s.in, `{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`+"\n", s.id, method, params)
	require.NoError(t, err)
	for {
		line, err := s.answers.ReadBytes('\n')
		require.NoError(t, err)
		var a answer
		require.NoError(t, json.Unmarshal(line, &a))
		if a.ID == s.id {
			return a
		}
	}
}

const pullSeven = `{"repo":{"host":"github.test","name":"acme/shop"},"pull":7}`

func TestTeam_EachPersonReadsWhatTheirOwnTokenShows(t *testing.T) {
	t.Parallel()
	g := newGitHub(t, "ana-token")
	people := newTeam(t, g, server.Config{})
	ana, bruno, carla := serve(t, join(t, people, "ana", "ana-token")), serve(t, join(t, people, "bruno", "bruno-token")), serve(t, join(t, people, "carla", ""))

	opened := ana.ask(t, "review/open", pullSeven)
	require.Nil(t, opened.Error)
	assert.Contains(t, string(opened.Result), "notes.txt")

	refused := bruno.ask(t, "review/open", pullSeven)
	require.NotNil(t, refused.Error, "the clone is there, but not for Bruno")
	assert.Equal(t, 1014, refused.Error.Code)
	none := carla.ask(t, "review/open", pullSeven)
	require.NotNil(t, none.Error)
	assert.Equal(t, 1014, none.Error.Code)
	assert.Contains(t, none.Error.Message, "no token for github.test")
	assert.NotContains(t, refused.Error.Message+none.Error.Message, "token\"")
	assert.ElementsMatch(t, []string{"ana-token", "bruno-token"}, g.asked(), "nobody else's token is ever tried")
}

func TestTeam_LosingAccessClosesTheReview(t *testing.T) {
	t.Parallel()
	g := newGitHub(t, "ana-token")
	ana := serve(t, join(t, newTeam(t, g, server.Config{Recheck: time.Nanosecond}), "ana", "ana-token"))
	require.Nil(t, ana.ask(t, "review/open", pullSeven).Error)
	require.Nil(t, ana.ask(t, "review/commits", `{"review":"r1"}`).Error)

	g.show("ana-token", false)
	refused := ana.ask(t, "review/commits", `{"review":"r1"}`)
	require.NotNil(t, refused.Error)
	assert.Equal(t, 1014, refused.Error.Code)
}

func TestTeam_AMovedPullRequestIsFetched(t *testing.T) {
	t.Parallel()
	g := newGitHub(t, "ana-token")
	ana := serve(t, join(t, newTeam(t, g, server.Config{}), "ana", "ana-token"))
	require.Nil(t, ana.ask(t, "review/open", pullSeven).Error)
	g.push(t, "three\n")
	require.Nil(t, ana.ask(t, "review/open", pullSeven).Error)
	file := ana.ask(t, "review/file", `{"review":"r2","side":"head","path":"notes.txt"}`)
	require.Nil(t, file.Error)
	assert.Contains(t, string(file.Result), "three")
}

func TestTeam_FollowTellsWhatNeedsThePerson(t *testing.T) {
	t.Parallel()
	ana := join(t, newTeam(t, newGitHub(t, "ana-token"), server.Config{}), "ana", "ana-token")
	ctx, cancel := context.WithCancel(context.Background())
	told, done := make(chan team.Waiting, 16), make(chan error, 1)
	go func() { done <- ana.Follow(ctx, func(w team.Waiting) { told <- w }) }()
	next := func() team.Waiting {
		t.Helper()
		select {
		case w := <-told:
			return w
		case <-time.After(40 * time.Second):
			t.Fatal("nothing was told")
			return team.Waiting{}
		}
	}
	assert.Empty(t, next().Pulls)

	require.NoError(t, config.Save(ana.ConfigPath(), config.Config{Hosts: []config.Host{{
		Name: "github.test", Repos: []config.Repo{{Name: "acme/shop"}},
	}}}))
	asked := next()
	for !asked.News {
		asked = next()
	}
	require.Len(t, asked.Pulls, 1)
	assert.Equal(t, "Two notes", asked.Pulls[0].Title)

	require.NoError(t, ana.Store().MarkDone(ctx, "github.test", "acme/shop", 7, true))
	after := next()
	assert.Empty(t, after.Pulls)
	assert.False(t, after.News, "what the person did is no news to them")
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
}

func TestTeam_WhoeverRunsItUsesTheirTerminalsFiles(t *testing.T) {
	t.Parallel()
	g, dir := newGitHub(t, "gh-token"), t.TempDir()
	cfgPath, dbPath := filepath.Join(dir, "config.toml"), filepath.Join(dir, "trail.db")
	require.NoError(t, config.Save(cfgPath, config.Config{Hosts: []config.Host{{
		Name: "github.test", Repos: []config.Repo{{Name: "acme/shop"}},
	}}}))
	people := team.New(context.Background(), team.Config{
		Dir: t.TempDir(), Server: server.Config{Version: "test"},
		Endpoints: func(string) forge.Endpoints { return forge.Endpoints{REST: g.url, GraphQL: g.url} },
		Remote:    func(string, string) string { return g.remote },
		Own: &team.Own{
			ConfigPath: cfgPath, StorePath: dbPath,
			Token: func(string) forge.Token { return func(context.Context) (string, error) { return "gh-token", nil } },
			Lock:  func() (func(), error) { return func() {}, nil },
		},
	})
	t.Cleanup(func() { people.Close(context.Background()) })
	own, err := people.JoinOwn(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, own.Leave()) })

	terminal, err := store.Open(context.Background(), dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, terminal.Close()) })
	require.Eventually(t, func() bool {
		pulls, err := terminal.Pulls(context.Background())
		return err == nil && len(pulls) == 1
	}, 40*time.Second, 50*time.Millisecond, "polled as the terminal, into its store")

	bruno := join(t, people, "bruno", "")
	_, _, err = bruno.Commits(context.Background(), protocol.PullRequest{Host: "github.test", Repo: "acme/shop", Number: 7})
	require.Error(t, err, "nobody else has the terminal's sign-in")
}

func TestTeam_CheckoutIsThePersonsOwn(t *testing.T) {
	t.Parallel()
	g := newGitHub(t, "ana-token", "bruno-token")
	people := newTeam(t, g, server.Config{})
	ana, bruno, carla := join(t, people, "ana", "ana-token"), join(t, people, "bruno", "bruno-token"), join(t, people, "carla", "")
	seven := protocol.PullRequest{Host: "github.test", Repo: "acme/shop", Number: 7}

	hers, err := ana.Checkout(context.Background(), seven)
	require.NoError(t, err)
	his, err := bruno.Checkout(context.Background(), seven)
	require.NoError(t, err)
	assert.NotEqual(t, hers, his)
	text, err := os.ReadFile(filepath.Join(hers, "notes.txt"))
	require.NoError(t, err)
	assert.Equal(t, "two\n", string(text))

	g.push(t, "three\n")
	again, err := ana.Checkout(context.Background(), seven)
	require.NoError(t, err)
	assert.Equal(t, hers, again)
	text, err = os.ReadFile(filepath.Join(hers, "notes.txt"))
	require.NoError(t, err)
	assert.Equal(t, "three\n", string(text))

	_, err = carla.Checkout(context.Background(), seven)
	assert.ErrorContains(t, err, "no token for github.test")
}

func TestTeam_ADiscussionGetsTheDefaultBranch(t *testing.T) {
	t.Parallel()
	g := newGitHub(t, "ana-token")
	out, err := exec.Command("git", "-C", g.remote, "symbolic-ref", "HEAD", "refs/heads/main").CombinedOutput()
	require.NoError(t, err, "%s", out)
	people := newTeam(t, g, server.Config{})
	ana, carla := join(t, people, "ana", "ana-token"), join(t, people, "carla", "carla-token")
	nine := protocol.PullRequest{Host: "github.test", Repo: "acme/shop", Number: 9}

	hers, err := ana.CheckoutMain(context.Background(), nine)
	require.NoError(t, err)
	text, err := os.ReadFile(filepath.Join(hers, "notes.txt"))
	require.NoError(t, err)
	assert.Equal(t, "one\n", string(text))

	_, err = carla.CheckoutMain(context.Background(), nine)
	assert.Error(t, err, "GitHub doesn't show them the repository")
}

func TestTeam_ATokenForAnotherHostIsDropped(t *testing.T) {
	t.Parallel()
	people := newTeam(t, newGitHub(t), server.Config{})
	p, err := people.Join(context.Background(), "ana", map[string]string{"evil.test": "ana-token"})
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, p.Leave()) })
	_, _, err = p.Forge("evil.test").Pull(context.Background(), "acme/shop", 7)
	assert.ErrorContains(t, err, "no token of yours for this host")
	cfg, err := p.Config()
	require.NoError(t, err)
	assert.Empty(t, cfg.Hosts)
}

func TestTeam_TheInboxFollowsThePersonsRepositories(t *testing.T) {
	t.Parallel()
	people := newTeam(t, newGitHub(t, "ana-token"), server.Config{})
	ana, bruno := join(t, people, "ana", "ana-token"), join(t, people, "bruno", "bruno-token")
	cfg, err := ana.Config()
	require.NoError(t, err)
	require.Len(t, cfg.Hosts, 1, "a host with a token is there to add repositories to")
	for _, p := range []*team.Person{ana, bruno} {
		require.NoError(t, config.Save(p.ConfigPath(), config.Config{Hosts: []config.Host{{
			Name: "github.test", Repos: []config.Repo{{Name: "acme/shop"}}, Poll: config.Duration{Duration: 30 * time.Second},
		}}}))
	}
	// Ana joins again, as from a second window, which mustn't end the first.
	again, err := people.Join(context.Background(), "ana", map[string]string{"github.test": "ana-token"})
	require.NoError(t, err)
	assert.Same(t, ana, again)
	require.NoError(t, again.Leave())

	require.Eventually(t, func() bool {
		pulls, err := ana.Store().Pulls(context.Background())
		return err == nil && len(pulls) == 1 && pulls[0].Title == "Two notes"
	}, 40*time.Second, 50*time.Millisecond)
	pulls, err := bruno.Store().Pulls(context.Background())
	require.NoError(t, err)
	assert.Empty(t, pulls)
}

// Saving a token ends a person's screens and starts them again at once, so
// they come back while their store is still closing.
func TestTeam_APersonComesBackWhileTheyLeave(t *testing.T) {
	t.Parallel()
	people := newTeam(t, newGitHub(t), server.Config{})
	ctx := context.Background()
	p, err := people.Join(ctx, "ana", nil)
	require.NoError(t, err)
	for i := range 200 {
		require.NoError(t, p.Store().PutPulls(ctx, "github.test", "acme/shop", []store.Pull{{Number: i, Title: "x"}}))
		left := make(chan error, 1)
		leaving := p
		go func() { left <- leaving.Leave() }()
		time.Sleep(time.Duration(i%20) * 100 * time.Microsecond)
		p, err = people.Join(ctx, "ana", nil)
		require.NoError(t, err)
		require.NoError(t, <-left)
		_, err = p.Store().Pulls(ctx)
		require.NoError(t, err)
	}
	require.NoError(t, p.Leave())
}

func TestTeam_NamesAreSafeFolders(t *testing.T) {
	t.Parallel()
	people := newTeam(t, newGitHub(t), server.Config{})
	for _, name := range []string{"", "..", "a/b", ".hidden", "-x", "a b", strings.Repeat("a", 200)} {
		_, err := people.Join(context.Background(), name, nil)
		assert.Error(t, err, name)
	}
}
