//go:build integration

package git_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/git"
)

func TestFolder_Snapshot(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		edit func(t *testing.T, f *fixture)
		want string
	}{
		{name: "nothing changed", edit: func(*testing.T, *fixture) {}, want: ""},
		{name: "edited, added, removed and staged", edit: func(t *testing.T, f *fixture) {
			t.Helper()
			f.write("a.txt", "changed\n")
			f.write("new/file.txt", "new\n")
			require.NoError(t, os.Remove(filepath.Join(f.dir, "gone.txt")))
			f.write("staged.txt", "staged\n")
			f.git("add", "staged.txt")
		}, want: "M\ta.txt\nD\tgone.txt\nA\tnew/file.txt\nA\tstaged.txt"},
		{name: "ignored files stay out", edit: func(_ *testing.T, f *fixture) {
			f.write("secret.env", "KEY=1\n")
			f.write("a.txt", "changed\n")
		}, want: "M\ta.txt"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.write("a.txt", "one\n")
			f.write("gone.txt", "gone\n")
			f.write(".gitignore", "*.env\n")
			head := f.commit("first")
			tt.edit(t, f)
			before := f.git("status", "--porcelain=v2", "--branch")
			repo := f.open(context.Background())

			got, err := repo.Folder(context.Background())
			require.NoError(t, err)
			again, err := repo.Folder(context.Background())
			require.NoError(t, err)

			assert.Equal(t, head, got.Head)
			assert.Equal(t, tt.want, f.git("diff", "--name-status", string(head), string(got.Snapshot)))
			assert.Equal(t, tt.want == "", got.Snapshot == head)
			assert.Equal(t, got, again, "the same files give the same snapshot")
			assert.Equal(t, before, f.git("status", "--porcelain=v2", "--branch"), "the reviewer's index and files stay as they are")
			assert.Empty(t, f.git("log", "--all", "--format=%s", "--not", "HEAD"), "no ref names the snapshot")
		})
	}
}

func TestFolder_Branches(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(f *fixture, head core.Commit)
		want  git.Folder
	}{
		{name: "no remote", setup: func(f *fixture, _ core.Commit) { f.git("checkout", "-q", "-b", "feature") },
			want: git.Folder{Branch: "feature", Trunk: "main"}},
		{name: "the remote's default branch", setup: func(f *fixture, head core.Commit) {
			f.git("update-ref", "refs/remotes/origin/main", string(head))
			f.git("update-ref", "refs/remotes/origin/develop", string(head))
			f.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/develop")
		}, want: git.Folder{Branch: "main", Trunk: "origin/develop"}},
		{name: "no default branch known", setup: func(f *fixture, head core.Commit) {
			f.git("update-ref", "refs/remotes/origin/main", string(head))
		}, want: git.Folder{Branch: "main", Trunk: "origin/main"}},
		{name: "no branch checked out", setup: func(f *fixture, _ core.Commit) {
			f.git("checkout", "-q", "--detach")
			f.git("branch", "-m", "main", "other")
		}, want: git.Folder{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.write("a.txt", "one\n")
			head := f.commit("first")
			tt.setup(f, head)
			tt.want.Head, tt.want.Snapshot = head, head

			got, err := f.open(context.Background()).Folder(context.Background())

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
