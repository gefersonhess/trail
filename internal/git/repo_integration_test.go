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
	"go.uber.org/goleak"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/git"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

type fixture struct {
	t   *testing.T
	dir string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, dir: t.TempDir()}
	f.git("init", "-q", "-b", "main")
	f.git("config", "user.email", "test@example.com")
	f.git("config", "user.name", "test")
	f.git("config", "commit.gpgsign", "false")
	return f
}

func (f *fixture) git(args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", f.dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	require.NoError(f.t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

func (f *fixture) write(path, content string) {
	f.t.Helper()
	full := filepath.Join(f.dir, path)
	require.NoError(f.t, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(f.t, os.WriteFile(full, []byte(content), 0o644))
}

func (f *fixture) commit(message string) core.Commit {
	f.t.Helper()
	f.git("add", "-A")
	f.git("commit", "-q", "--allow-empty", "-m", message)
	return core.Commit(f.git("rev-parse", "HEAD"))
}

func (f *fixture) open(ctx context.Context) *git.Repo {
	f.t.Helper()
	repo, err := git.Open(ctx, f.dir)
	require.NoError(f.t, err)
	return repo
}

func TestOpen(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write("sub/dir/file.txt", "x\n")
	at := f.commit("first")

	t.Run("from a subdirectory finds the root", func(t *testing.T) {
		t.Parallel()
		repo, err := git.Open(context.Background(), filepath.Join(f.dir, "sub", "dir"))
		require.NoError(t, err)

		content, err := repo.ReadFile(context.Background(), at, "sub/dir/file.txt")

		require.NoError(t, err)
		assert.Equal(t, "x\n", string(content))
	})

	tests := []struct {
		name string
		path string
	}{
		{name: "a directory outside any repository", path: t.TempDir()},
		{name: "a path that doesn't exist", path: filepath.Join(f.dir, "missing")},
		{name: "a file", path: filepath.Join(f.dir, "sub", "dir", "file.txt")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := git.Open(context.Background(), tt.path)

			require.ErrorIs(t, err, git.ErrNotRepository)
		})
	}
}

func TestResolve(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	first := f.commit("first")
	second := f.commit("second")
	f.git("branch", "feature", string(first))
	f.git("tag", "v1", string(second))
	repo := f.open(context.Background())

	tests := []struct {
		name    string
		rev     string
		want    core.Commit
		wantErr error
	}{
		{name: "branch", rev: "feature", want: first},
		{name: "tag", rev: "v1", want: second},
		{name: "relative", rev: "HEAD~1", want: first},
		{name: "abbreviated hash", rev: string(second)[:8], want: second},
		{name: "unknown", rev: "nope", wantErr: git.ErrUnknownRevision},
		{name: "empty", rev: "", wantErr: git.ErrUnknownRevision},
		{name: "looks like an option", rev: "--all", wantErr: git.ErrUnknownRevision},
		{name: "a tree, not a commit", rev: "HEAD^{tree}", wantErr: git.ErrUnknownRevision},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := repo.Resolve(context.Background(), tt.rev)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestMergeBase(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	fork := f.commit("fork point")
	f.git("checkout", "-q", "-b", "feature")
	feature := f.commit("on feature")
	f.git("checkout", "-q", "main")
	main := f.commit("on main")
	f.git("checkout", "-q", "--orphan", "unrelated")
	unrelated := f.commit("no shared history")
	repo := f.open(context.Background())

	t.Run("forked branches", func(t *testing.T) {
		t.Parallel()

		got, err := repo.MergeBase(context.Background(), main, feature)

		require.NoError(t, err)
		assert.Equal(t, fork, got)
	})
	t.Run("unrelated histories", func(t *testing.T) {
		t.Parallel()

		_, err := repo.MergeBase(context.Background(), main, unrelated)

		require.ErrorIs(t, err, git.ErrNoMergeBase)
	})
}

func TestDiff(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write("keep.go", "package a\n\nfunc A() {}\n")
	f.write("move.txt", strings.Repeat("line\n", 20))
	f.write("gone.txt", "bye\n")
	f.write("b/inner.txt", "inside a directory named b\n")
	base := f.commit("base")
	f.write("keep.go", "package a\n\nfunc A() { _ = 1 }\n")
	f.git("mv", "move.txt", "moved.txt")
	require.NoError(t, os.Remove(filepath.Join(f.dir, "gone.txt")))
	f.write("café.txt", "new\n")
	f.write("b/inner.txt", "changed\n")
	head := f.commit("head")

	for key, value := range map[string]string{
		"diff.noprefix":       "true",
		"diff.mnemonicPrefix": "true",
		"diff.relative":       "true",
		"diff.renames":        "false",
		"diff.submodule":      "log",
		"diff.external":       "false",
		"color.diff":          "always",
		"color.ui":            "always",
		"core.quotePath":      "false",
	} {
		f.git("config", key, value)
	}
	repo := f.open(context.Background())

	files, err := repo.Diff(context.Background(), base, head)

	require.NoError(t, err)
	type shape struct {
		Path, OldPath string
		Status        core.FileStatus
		Hunks         int
	}
	var got []shape
	for _, file := range files {
		got = append(got, shape{Path: file.Path, OldPath: file.OldPath, Status: file.Status, Hunks: len(file.Hunks)})
	}
	assert.ElementsMatch(t, []shape{
		{Path: "b/inner.txt", OldPath: "b/inner.txt", Status: core.FileModified, Hunks: 1},
		{Path: "café.txt", Status: core.FileAdded, Hunks: 1},
		{Path: "gone.txt", OldPath: "gone.txt", Status: core.FileDeleted, Hunks: 1},
		{Path: "keep.go", OldPath: "keep.go", Status: core.FileModified, Hunks: 1},
		{Path: "moved.txt", OldPath: "move.txt", Status: core.FileRenamed},
	}, got)
}

func TestDiff_StopsWhenTheContextIsCancelled(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	base := f.commit("base")
	f.write("a.txt", "a\n")
	head := f.commit("head")
	repo := f.open(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := repo.Diff(ctx, base, head)

	require.Error(t, err)
}

func TestReadFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write("a.txt", "first\n")
	first := f.commit("first")
	f.write("a.txt", "second\n")
	second := f.commit("second")
	repo := f.open(context.Background())

	tests := []struct {
		name    string
		at      core.Commit
		path    string
		want    string
		wantErr bool
	}{
		{name: "older version", at: first, path: "a.txt", want: "first\n"},
		{name: "newer version", at: second, path: "a.txt", want: "second\n"},
		{name: "missing path", at: second, path: "b.txt", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := repo.ReadFile(context.Background(), tt.at, tt.path)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(got))
		})
	}
}

// Generated reads linguist-generated from .gitattributes at a commit, not
// from the working tree, so it works in a bare clone and for any commit.
func TestGenerated(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write(".gitattributes", "db/gen/** linguist-generated=true\n*.pb.go linguist-generated\nkeep.pb.go -linguist-generated\n")
	f.write("a.txt", "a\n")
	before := f.commit("attributes")
	f.write(".gitattributes", "")
	after := f.commit("no attributes")
	repo := f.open(context.Background())
	paths := []string{"db/gen/q.go", "db/q.sql", "api/x.pb.go", "keep.pb.go", "dir with space/a b.go"}

	tests := []struct {
		name string
		at   core.Commit
		want map[string]bool
	}{
		{name: "marked", at: before, want: map[string]bool{"db/gen/q.go": true, "api/x.pb.go": true}},
		{name: "unmarked at a later commit", at: after, want: map[string]bool{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := repo.Generated(context.Background(), tt.at, paths)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestInheritedGitVariablesAreIgnored(t *testing.T) {
	other := newFixture(t)
	other.commit("elsewhere")
	f := newFixture(t)
	head := f.commit("here")
	t.Setenv("GIT_DIR", filepath.Join(other.dir, ".git"))

	repo, err := git.Open(context.Background(), f.dir)
	require.NoError(t, err)
	got, err := repo.Resolve(context.Background(), "HEAD")

	require.NoError(t, err)
	assert.Equal(t, head, got)
}

func TestExport(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write("a.txt", "old\n")
	base := f.commit("base")
	f.write("a.txt", "new\n")
	f.write("deep/er/b.go", "package er\n")
	f.write("run.sh", "#!/bin/sh\n")
	require.NoError(t, os.Chmod(filepath.Join(f.dir, "run.sh"), 0o755))
	require.NoError(t, os.Symlink("a.txt", filepath.Join(f.dir, "link")))
	head := f.commit("head")
	f.write("a.txt", "uncommitted\n")
	repo := f.open(context.Background())

	t.Run("writes the commit's files, not the work tree's", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()

		require.NoError(t, repo.Export(context.Background(), head, dir, nil))

		read := func(name string) string {
			content, err := os.ReadFile(filepath.Join(dir, name))
			require.NoError(t, err)
			return string(content)
		}
		assert.Equal(t, "new\n", read("a.txt"))
		assert.Equal(t, "package er\n", read("deep/er/b.go"))
		info, err := os.Stat(filepath.Join(dir, "run.sh"))
		require.NoError(t, err)
		assert.NotZero(t, info.Mode().Perm()&0o100, "executable bit kept")
		_, err = os.Lstat(filepath.Join(dir, "link"))
		assert.ErrorIs(t, err, os.ErrNotExist, "symbolic links are left out")
	})
	t.Run("an older commit", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()

		require.NoError(t, repo.Export(context.Background(), base, dir, nil))

		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, "a.txt", entries[0].Name())
	})
	t.Run("a directory that doesn't exist", func(t *testing.T) {
		t.Parallel()

		err := repo.Export(context.Background(), head, filepath.Join(t.TempDir(), "missing"), nil)

		require.Error(t, err)
	})
}

func TestLog(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	base := f.commit("base")
	first := f.commit("add 100% of the café")
	second := f.commit("fix: second\n\nwith a body that isn't part of the subject")
	f.git("checkout", "-q", "-b", "side", string(first))
	f.commit("on the side")
	f.git("checkout", "-q", "-")
	f.git("merge", "-q", "--no-ff", "-m", "merge the side", "side")
	merge := core.Commit(f.git("rev-parse", "HEAD"))
	repo := f.open(context.Background())

	tests := []struct {
		name     string
		from, to core.Commit
		want     []core.CommitInfo
	}{
		{
			name: "a merge is marked", from: core.Commit(f.git("rev-parse", "side")), to: merge,
			want: []core.CommitInfo{
				{ID: second, Short: f.git("rev-parse", "--short", string(second)), Subject: "fix: second", Author: "test", Date: f.git("show", "-s", "--format=%cI", string(second))},
				{ID: merge, Short: f.git("rev-parse", "--short", string(merge)), Subject: "merge the side", Author: "test", Date: f.git("show", "-s", "--format=%cI", string(merge)), Merge: true},
			},
		},
		{
			name: "oldest first, from just after from up to to",
			from: base, to: second,
			want: []core.CommitInfo{
				{ID: first, Short: f.git("rev-parse", "--short", string(first)), Subject: "add 100% of the café", Author: "test", Date: f.git("show", "-s", "--format=%cI", string(first))},
				{ID: second, Short: f.git("rev-parse", "--short", string(second)), Subject: "fix: second", Author: "test", Date: f.git("show", "-s", "--format=%cI", string(second))},
			},
		},
		{name: "no commits between a commit and itself", from: second, to: second, want: []core.CommitInfo{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := repo.Log(context.Background(), tt.from, tt.to)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestStat(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write("a.txt", "four")
	f.write("dir/b.txt", "")
	f.write("with space.txt", "x")
	at := f.commit("files")
	repo := f.open(context.Background())

	tests := []struct {
		name    string
		path    string
		want    int64
		wantErr error
	}{
		{name: "a file", path: "a.txt", want: 4},
		{name: "an empty file in a directory", path: "dir/b.txt", want: 0},
		{name: "a name with a space", path: "with space.txt", want: 1},
		{name: "a missing path", path: "nope.txt", wantErr: git.ErrFileNotFound},
		{name: "a directory", path: "dir", wantErr: git.ErrFileNotFound},
		{name: "a path with a newline", path: "a.txt\nb", wantErr: git.ErrFileNotFound},
		{name: "a path out of the repository", path: "../a.txt", wantErr: git.ErrFileNotFound},
		{name: "a path that isn't clean", path: "./a.txt", wantErr: git.ErrFileNotFound},
		{name: "an absolute path", path: "/a.txt", wantErr: git.ErrFileNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := repo.Stat(context.Background(), at, tt.path)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestFilesContaining(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write("a.go", "func Save() {}\n")
	f.write("dir/b.go", "x.Save(1)\n")
	f.write("dir/c.go", "SaveAll()\n")
	f.write("with space.go", "// Save it\n")
	at := f.commit("files")
	f.write("later.go", "Save()\n")
	f.commit("later")
	repo := f.open(context.Background())

	tests := []struct {
		name string
		word string
		want []string
	}{
		{name: "whole words only, at the commit asked for", word: "Save", want: []string{"a.go", "dir/b.go", "with space.go"}},
		{name: "no file has it", word: "Load", want: []string{}},
		{name: "a word that looks like an option", word: "--all", want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := repo.FilesContaining(context.Background(), at, tt.word)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
