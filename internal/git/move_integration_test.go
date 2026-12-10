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

	"github.com/gefersonhess/trail-server/internal/core"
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
	require.NoError(t, repo.Export(ctx, base, moved))
	changes, err := repo.MoveExport(ctx, base, head, moved)
	require.NoError(t, err)
	fresh := t.TempDir()
	require.NoError(t, repo.Export(ctx, head, fresh))

	assert.Equal(t, tree(t, fresh), tree(t, moved), "the moved export is the head's export")
	assert.ElementsMatch(t, []core.PathChange{
		{Path: "added/deep/new.go", Kind: core.PathCreated},
		{Path: "becomes-link.txt", Kind: core.PathDeleted},
		{Path: "changed.txt", Kind: core.PathChanged},
		{Path: "gone/only.go", Kind: core.PathDeleted},
		{Path: "run.sh", Kind: core.PathChanged},
	}, changes)

	t.Run("to the same commit changes nothing", func(t *testing.T) {
		changes, err := repo.MoveExport(ctx, head, head, moved)

		require.NoError(t, err)
		assert.Empty(t, changes)
		assert.Equal(t, tree(t, fresh), tree(t, moved))
	})
}
