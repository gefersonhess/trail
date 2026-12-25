//go:build integration

package git_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/core"
)

// tree reads every regular file under dir: its content, and "+x" after it
// when it's executable.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if info.Mode().Perm()&0o100 != 0 {
			content = append(content, "+x"...)
		}
		files[filepath.ToSlash(rel)] = string(content)
		return nil
	})
	require.NoError(t, err)
	return files
}

func TestMoveExport(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write("kept.txt", "kept\n")
	f.write("changed.txt", "old\n")
	f.write("gone/only.go", "package gone\n")
	f.write("run.sh", "#!/bin/sh\n")
	f.write("becomes-link.txt", "file\n")
	base := f.commit("base")
	f.write("changed.txt", "new\n")
	f.write("added/deep/new.go", "package deep\n")
	f.git("rm", "-q", "-r", "gone")
	require.NoError(t, os.Chmod(filepath.Join(f.dir, "run.sh"), 0o755))
	f.git("rm", "-q", "becomes-link.txt")
	require.NoError(t, os.Symlink("kept.txt", filepath.Join(f.dir, "becomes-link.txt")))
	head := f.commit("head")
	repo := f.open(context.Background())
	ctx := context.Background()

	moved := t.TempDir()
	require.NoError(t, repo.Export(ctx, base, moved, nil))
	changes, err := repo.MoveExport(ctx, base, head, moved, nil)
	require.NoError(t, err)
	fresh := t.TempDir()
	require.NoError(t, repo.Export(ctx, head, fresh, nil))

	assert.Equal(t, tree(t, fresh), tree(t, moved), "the moved export is the head's export")
	assert.ElementsMatch(t, []core.PathChange{
		{Path: "added/deep/new.go", Kind: core.PathCreated},
		{Path: "becomes-link.txt", Kind: core.PathDeleted},
		{Path: "changed.txt", Kind: core.PathChanged},
		{Path: "gone/only.go", Kind: core.PathDeleted},
		{Path: "run.sh", Kind: core.PathChanged},
	}, changes)

	t.Run("to the same commit changes nothing", func(t *testing.T) {
		changes, err := repo.MoveExport(ctx, head, head, moved, nil)

		require.NoError(t, err)
		assert.Empty(t, changes)
		assert.Equal(t, tree(t, fresh), tree(t, moved))
	})
}

// Some file systems find a file under a name in another case, macOS's under one
// spelled with a ligature, and an older one of its under one with an invisible
// character.
func TestExport_LeavesOut(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write("kept.txt", "kept\n")
	f.write(".cargo/config.toml", "old\n")
	f.write("rust-toolchain.toml", "old\n")
	base := f.commit("base")
	f.write(".cargo/config.toml", "new\n")
	f.write("member/.Cargo/config.toml", "new\n")
	f.write("member/RUST-toolchain.toml", "new\n")
	f.write("member/ru\ufb06-toolchain.toml", "new\n")
	f.write("member/ru\ufb05-toolchain.toml", "new\n")
	f.write(".car\u200dgo/config.toml", "new\n")
	f.write("my.cargo/kept.txt", "kept\n")
	f.git("rm", "-q", "--cached", "rust-toolchain.toml")
	require.NoError(t, os.Remove(filepath.Join(f.dir, "rust-toolchain.toml")))
	head := f.commit("head")
	repo := f.open(context.Background())
	ctx := context.Background()
	leaveOut := []string{".cargo", "rust-toolchain.toml"}
	want := map[string]string{"kept.txt": "kept\n", "my.cargo/kept.txt": "kept\n"}

	fresh, moved := t.TempDir(), t.TempDir()
	require.NoError(t, repo.Export(ctx, head, fresh, leaveOut))
	require.NoError(t, repo.Export(ctx, base, moved, leaveOut))
	changes, err := repo.MoveExport(ctx, base, head, moved, leaveOut)
	require.NoError(t, err)

	assert.Equal(t, want, tree(t, fresh))
	assert.Equal(t, want, tree(t, moved))
	assert.Equal(t, []core.PathChange{{Path: "my.cargo/kept.txt", Kind: core.PathCreated}}, changes)
}
