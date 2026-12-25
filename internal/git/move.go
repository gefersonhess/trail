package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/gefersonhess/trail/internal/core"
)

var errBadRawDiff = errors.New("unexpected git diff --raw output")

// MoveExport turns dir, an Export of from, into an Export of to by writing
// only the files that differ between the two, and returns what it changed.
// It follows Export's rules: regular files only, with their executable bit;
// a file that became a symbolic link or a submodule is deleted. A directory
// left empty stays, as nothing reads empty directories. leaveOut must be what
// dir was exported with.
func (r *Repo) MoveExport(ctx context.Context, from, to core.Commit, dir string, leaveOut []string) (changes []core.PathChange, err error) {
	out, err := run(ctx, r.root, "diff", "--raw", "-z", "--no-renames", "--no-abbrev", "--no-ext-diff", "--no-textconv",
		"--end-of-options", string(from), string(to))
	if err != nil {
		return nil, fmt.Errorf("listing changed files: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("opening export directory: %w", err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("closing export directory: %w", closeErr))
		}
	}()

	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(fields) == 1 && fields[0] == "" {
		return nil, nil
	}
	if len(fields)%2 != 0 {
		return nil, errBadRawDiff
	}
	for i := 0; i < len(fields); i += 2 {
		modes := strings.Fields(strings.TrimPrefix(fields[i], ":"))
		if len(modes) < 2 {
			return nil, errBadRawDiff
		}
		name := fields[i+1]
		if isLeftOut(name, leaveOut) {
			continue
		}
		kind, err := r.move(ctx, root, to, name, modes[0], modes[1])
		if err != nil {
			return nil, fmt.Errorf("updating a file: %w", err)
		}
		if kind != core.PathChangeUnknown {
			changes = append(changes, core.PathChange{Path: name, Kind: kind})
		}
	}
	return changes, nil
}

// move brings one file of the export to its version at to. It returns
// PathChangeUnknown for a change Export can't see, such as a symbolic link
// that changed target.
func (r *Repo) move(ctx context.Context, root *os.Root, to core.Commit, name, oldMode, newMode string) (core.PathChangeKind, error) {
	wasFile, isFile := regular(oldMode), regular(newMode)
	if !isFile {
		if !wasFile {
			return core.PathChangeUnknown, nil
		}
		if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return core.PathChangeUnknown, fmt.Errorf("deleting file: %w", err)
		}
		return core.PathDeleted, nil
	}
	content, err := r.ReadFile(ctx, to, name)
	if err != nil {
		return core.PathChangeUnknown, fmt.Errorf("reading file: %w", err)
	}
	if err := mkdirAll(root, path.Dir(name)); err != nil {
		return core.PathChangeUnknown, fmt.Errorf("creating directory: %w", err)
	}
	// os.Root in Go 1.24 has no Chmod, so a file whose executable bit changed
	// is written anew rather than truncated in place.
	if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return core.PathChangeUnknown, fmt.Errorf("replacing file: %w", err)
	}
	perm := fs.FileMode(0o644)
	if newMode == "100755" {
		perm = 0o755
	}
	if err := writeFile(root, name, perm, bytes.NewReader(content)); err != nil {
		return core.PathChangeUnknown, fmt.Errorf("writing file: %w", err)
	}
	if !wasFile {
		return core.PathCreated, nil
	}
	return core.PathChanged, nil
}

// regular is true for git's modes of a regular file, executable or not.
func regular(mode string) bool {
	return mode == "100644" || mode == "100755"
}
