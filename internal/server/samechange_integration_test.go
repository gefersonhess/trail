//go:build integration

package server_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/server"
)

const priceFile = `package shop

func Price(n int) int {
	return n
}

func Tax(n int) int {
	return n / 10
}

func Ship(n int) int {
	return n + 5
}
`

func TestSameChange(t *testing.T) {
	t.Parallel()
	const taxed = "return n / 8"
	tests := []struct {
		name string
		// push does to the pull request's branch what its author did after the
		// review.
		push func(r *shop)
		want bool
	}{
		{name: "merged main", want: true, push: func(r *shop) { r.git("merge", "-q", "--no-edit", "main") }},
		{name: "rebased", want: true, push: func(r *shop) { r.git("rebase", "-q", "main") }},
		{name: "formatted", want: true, push: func(r *shop) { r.replace(taxed, "return n /\n\t\t8") }},
		{name: "an empty commit", want: true, push: func(r *shop) { r.git("commit", "-q", "--allow-empty", "-m", "ci") }},
		{name: "another change", push: func(r *shop) { r.replace(taxed, "return n / 7") }},
		{name: "merged main and changed more", push: func(r *shop) {
			r.git("merge", "-q", "--no-edit", "main")
			r.replace("return n + 6", "return n + 7")
		}},
		{name: "a new file", push: func(r *shop) { r.write("new.go", "package shop\n") }},
		{name: "taken back", push: func(r *shop) { r.replace(taxed, "return n / 10") }},
		{name: "a space inside a string", push: func(r *shop) { r.replace(`"a b"`, `"a  b"`) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newShop(t)
			r.git("checkout", "-q", "-b", "tax")
			r.replace("return n / 10", taxed)
			r.write("name.go", "package shop\n\nconst Name = \"a b\"\n")
			before := r.git("rev-parse", "HEAD")
			r.git("checkout", "-q", "main")
			r.replace("return n + 5", "return n + 6")
			r.git("checkout", "-q", "tax")
			tt.push(r)

			got, err := server.SameChange(t.Context(), r.dir, "main", before, "tax")
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	t.Run("a head the repository no longer has", func(t *testing.T) {
		t.Parallel()
		_, err := server.SameChange(t.Context(), newShop(t).dir, "main", "4be2c1d4be2c1d4be2c1d4be2c1d4be2c1d4be2c", "main")
		require.Error(t, err)
	})
}

// shop is a repository with one file on main.
type shop struct {
	t   *testing.T
	dir string
}

func newShop(t *testing.T) *shop {
	t.Helper()
	r := &shop{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.write("price.go", priceFile)
	return r
}

func (r *shop) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir, "-c", "user.email=t@e", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	require.NoError(r.t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

func (r *shop) write(name, text string) {
	r.t.Helper()
	require.NoError(r.t, os.WriteFile(filepath.Join(r.dir, name), []byte(text), 0o600))
	r.git("add", "-A")
	r.git("commit", "-q", "-m", name)
}

// replace commits new in place of old, which one file has.
func (r *shop) replace(old, new string) {
	r.t.Helper()
	files, err := filepath.Glob(filepath.Join(r.dir, "*.go"))
	require.NoError(r.t, err)
	for _, f := range files {
		text, err := os.ReadFile(f)
		require.NoError(r.t, err)
		if strings.Contains(string(text), old) {
			r.write(filepath.Base(f), strings.Replace(string(text), old, new, 1))
			return
		}
	}
	r.t.Fatalf("no file has %q", old)
}
