//go:build integration

package git_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/git"
)

// pullRemote is a repository playing a forge: main, and a pull request head
// under refs/pull/1/head that no branch points at.
func pullRemote(t *testing.T) (f *fixture, main, pull core.Commit) {
	t.Helper()
	f = newFixture(t)
	f.write("a.txt", "a\n")
	main = f.commit("main")
	f.git("checkout", "-q", "-b", "topic")
	f.write("a.txt", "b\n")
	pull = f.commit("pull request")
	f.git("update-ref", "refs/pull/1/head", string(pull))
	f.git("checkout", "-q", "main")
	f.git("branch", "-q", "-D", "topic")
	return f, main, pull
}

// clone is a repository with remote as origin that has fetched nothing.
func clone(t *testing.T, remote string) *fixture {
	t.Helper()
	f := newFixture(t)
	f.write("local.txt", "local\n")
	f.commit("local")
	f.git("remote", "add", "origin", remote)
	return f
}

func TestFetch(t *testing.T) {
	t.Parallel()
	remote, main, pull := pullRemote(t)

	tests := []struct {
		name string
		revs []string
		want []core.Commit
	}{
		{name: "a branch and a pull request ref", revs: []string{"main", "refs/pull/1/head"}, want: []core.Commit{main, pull}},
		{name: "a full commit id", revs: []string{string(pull)}, want: []core.Commit{pull}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			local := clone(t, remote.dir)
			repo := local.open(context.Background())
			branches, head := local.git("for-each-ref", "refs/heads", "refs/remotes", "refs/tags"), local.git("rev-parse", "HEAD")

			got, err := repo.Fetch(context.Background(), "origin", tt.revs, git.Credentials{})

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Empty(t, local.git("for-each-ref", "refs/trail"), "no ref is left behind")
			assert.Equal(t, branches, local.git("for-each-ref", "refs/heads", "refs/remotes", "refs/tags"), "no branch, remote-tracking ref or tag changes")
			assert.Equal(t, head, local.git("rev-parse", "HEAD"))
		})
	}
}

// A commit the repository already has is never fetched, so it resolves even
// when the remote can't be reached.
func TestFetch_PresentCommit(t *testing.T) {
	t.Parallel()
	local := clone(t, filepath.Join(t.TempDir(), "gone"))
	have := core.Commit(local.git("rev-parse", "HEAD"))
	repo := local.open(context.Background())

	got, err := repo.Fetch(context.Background(), "origin", []string{string(have)}, git.Credentials{})

	require.NoError(t, err)
	assert.Equal(t, []core.Commit{have}, got)
}

func TestFetch_Errors(t *testing.T) {
	t.Parallel()
	remote, _, _ := pullRemote(t)
	local := clone(t, remote.dir)
	repo := local.open(context.Background())

	tests := []struct {
		name    string
		remote  string
		revs    []string
		wantErr error
	}{
		{name: "a remote the repository doesn't have", remote: "upstream", revs: []string{"main"}, wantErr: git.ErrUnknownRemote},
		{name: "a ref the remote doesn't have", remote: "origin", revs: []string{"refs/pull/9/head"}, wantErr: git.ErrFetchFailed},
		{name: "a refspec smuggled into a name", remote: "origin", revs: []string{"main:refs/heads/main"}, wantErr: git.ErrFetchFailed},
		{name: "a forced refspec", remote: "origin", revs: []string{"+main"}, wantErr: git.ErrFetchFailed},
		{name: "a name that reads as an option", remote: "origin", revs: []string{"--upload-pack=touch x"}, wantErr: git.ErrFetchFailed},
		{name: "a name git can't store", remote: "origin", revs: []string{"a..b"}, wantErr: git.ErrFetchFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := repo.Fetch(context.Background(), tt.remote, tt.revs, git.Credentials{})

			require.ErrorIs(t, err, tt.wantErr)
		})
	}
	assert.Empty(t, local.git("for-each-ref", "refs/trail"), "nothing was fetched")
}

// authServer serves remote over git's smart HTTP protocol and refuses any
// request without the token as the password.
func authServer(t *testing.T, remote *fixture, token string) *httptest.Server {
	t.Helper()
	execPath, err := exec.Command("git", "--exec-path").Output()
	require.NoError(t, err)
	backend := &cgi.Handler{
		Path: filepath.Join(strings.TrimSpace(string(execPath)), "git-http-backend"),
		Env:  []string{"GIT_PROJECT_ROOT=" + filepath.Dir(remote.dir), "GIT_HTTP_EXPORT_ALL=1"},
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != want {
			w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestFetch_Token(t *testing.T) {
	t.Parallel()
	const token = "github_pat_test_only_0123456789"
	remote, _, pull := pullRemote(t)
	server := authServer(t, remote, token)
	url := server.URL + "/" + filepath.Base(remote.dir)

	tests := []struct {
		name    string
		creds   git.Credentials
		wantErr bool
	}{
		{name: "the token for the remote's host is sent", creds: git.Credentials{URL: server.URL, Token: token}},
		{name: "no token is refused", creds: git.Credentials{}, wantErr: true},
		{name: "a token for another host isn't sent", creds: git.Credentials{URL: "https://github.com", Token: token}, wantErr: true},
		{name: "a wrong token is refused", creds: git.Credentials{URL: server.URL, Token: "wrong"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			local := clone(t, url)
			repo := local.open(context.Background())

			got, err := repo.Fetch(context.Background(), "origin", []string{"refs/pull/1/head"}, tt.creds)

			if tt.wantErr {
				require.ErrorIs(t, err, git.ErrFetchFailed)
				assert.NotContains(t, err.Error(), token, "the token never shows in an error")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []core.Commit{pull}, got)
			assert.NotContains(t, local.git("config", "--list", "--local"), token, "the token is never written to the repository")
		})
	}
}
