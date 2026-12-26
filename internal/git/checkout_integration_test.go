//go:build integration

package git_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckout_FollowsTheHeadUntilSomeoneWorksThere(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		work  func(t *testing.T, dir string)
		moves bool
	}{
		{name: "nobody has worked there", work: func(*testing.T, string) {}, moves: true},
		{name: "a file is edited", work: func(t *testing.T, dir string) {
			t.Helper()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("mine\n"), 0o600))
		}},
		{name: "a file is new", work: func(t *testing.T, dir string) {
			t.Helper()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "new.txt"), []byte("mine\n"), 0o600))
		}},
		{name: "something is committed", work: func(t *testing.T, dir string) {
			t.Helper()
			gitIn(t, dir, "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "mine")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := newFixture(t)
			f.write("a.txt", "one\n")
			f.commit("first")
			// A pull request from a fork has a head no branch here holds.
			f.git("checkout", "-q", "--detach")
			f.write("a.txt", "two\n")
			first := f.commit("second")
			repo := f.open(ctx)
			dir := filepath.Join(t.TempDir(), "acme", "shop", "7")

			require.NoError(t, repo.Checkout(ctx, dir, "https://github.test/acme/shop.git", "tax", first))
			assert.Equal(t, string(first), gitIn(t, dir, "rev-parse", "HEAD"))
			assert.Equal(t, "tax", gitIn(t, dir, "branch", "--show-current"))
			assert.Equal(t, "https://github.test/acme/shop.git", gitIn(t, dir, "remote", "get-url", "origin"))
			assert.Empty(t, gitIn(t, dir, "status", "--porcelain"))

			tt.work(t, dir)
			before := gitIn(t, dir, "rev-parse", "HEAD") + gitIn(t, dir, "status", "--porcelain")
			f.write("a.txt", "three\n")
			second := f.commit("third")
			require.NoError(t, repo.Checkout(ctx, dir, "https://github.test/acme/shop.git", "tax", second))
			after := gitIn(t, dir, "rev-parse", "HEAD") + gitIn(t, dir, "status", "--porcelain")
			if tt.moves {
				assert.Equal(t, string(second), after)
			} else {
				assert.Equal(t, before, after)
			}
			left, err := os.ReadDir(filepath.Dir(dir))
			require.NoError(t, err)
			assert.Len(t, left, 1)
		})
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	require.NoError(t, err, "%s", out)
	return strings.TrimSpace(string(out))
}
