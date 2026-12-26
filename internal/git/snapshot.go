package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/gefersonhess/trail/internal/core"
)

// Folder is where a work tree stands: what is checked out, and its files as
// they are now.
type Folder struct {
	Head core.Commit
	// Snapshot is Head with every uncommitted change on top, or Head itself
	// when there is none.
	Snapshot core.Commit
	// Branch is empty when no branch is checked out.
	Branch string
	// Trunk is the branch others start from, such as origin/main, or empty
	// when the repository has none.
	Trunk string
}

// Folder reads the work tree. The snapshot is a commit no ref names, made
// through an index of its own: the reviewer's index, branches and files stay
// as they are. The same files over the same head give the same commit.
func (r *Repo) Folder(ctx context.Context) (Folder, error) {
	head, err := r.Resolve(ctx, "HEAD")
	if err != nil {
		return Folder{}, fmt.Errorf("resolving HEAD: %w", err)
	}
	f := Folder{Head: head}
	if f.Snapshot, err = r.snapshot(ctx, head); err != nil {
		return Folder{}, err
	}
	branch, err := run(ctx, r.root, "branch", "--show-current")
	if err != nil {
		return Folder{}, fmt.Errorf("reading the current branch: %w", err)
	}
	f.Branch = strings.TrimSpace(string(branch))
	if f.Trunk, err = r.trunk(ctx); err != nil {
		return Folder{}, err
	}
	return f, nil
}

func (r *Repo) snapshot(ctx context.Context, head core.Commit) (_ core.Commit, err error) {
	dir, err := os.MkdirTemp("", "trail-index-")
	if err != nil {
		return "", fmt.Errorf("making a folder for the index: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	index := filepath.Join(dir, "index")
	own, err := run(ctx, r.root, "rev-parse", "--git-path", "index")
	if err != nil {
		return "", fmt.Errorf("finding the index: %w", err)
	}
	from := strings.TrimSuffix(string(own), "\n")
	if !filepath.IsAbs(from) {
		from = filepath.Join(r.root, from)
	}
	// A copy knows which files haven't changed, so git reads only the others.
	if err := copyFile(from, index); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("copying the index: %w", err)
	}
	git := func(args ...string) (string, error) {
		out, err := runWith(ctx, r.root, snapshotEnv(index), args...)
		return strings.TrimSpace(string(out)), err
	}
	if _, err := git("add", "--all"); err != nil {
		return "", fmt.Errorf("reading the changed files: %w", err)
	}
	tree, err := git("write-tree")
	if err != nil {
		return "", fmt.Errorf("writing the snapshot's tree: %w", err)
	}
	committed, err := git("rev-parse", string(head)+"^{tree}")
	if err != nil {
		return "", fmt.Errorf("reading HEAD's tree: %w", err)
	}
	if tree == committed {
		return head, nil
	}
	commit, err := git("commit-tree", tree, "-p", string(head), "-m", "Uncommitted changes")
	if err != nil {
		return "", fmt.Errorf("writing the snapshot: %w", err)
	}
	return core.Commit(commit), nil
}

// snapshotEnv fixes the author and the dates, so a snapshot's id depends only
// on its files and its head.
func snapshotEnv(index string) []string {
	return []string{
		"GIT_INDEX_FILE=" + index,
		"GIT_AUTHOR_NAME=trail", "GIT_AUTHOR_EMAIL=", "GIT_AUTHOR_DATE=2000-01-01T00:00:00Z",
		"GIT_COMMITTER_NAME=trail", "GIT_COMMITTER_EMAIL=", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z",
	}
}

func (r *Repo) trunk(ctx context.Context) (string, error) {
	out, err := run(ctx, r.root, "for-each-ref", "--format=%(refname:short) %(symref:short)",
		"refs/remotes/origin/HEAD", "refs/remotes/origin/main", "refs/remotes/origin/master", "refs/heads/main", "refs/heads/master")
	if err != nil {
		return "", fmt.Errorf("finding the main branch: %w", err)
	}
	found := map[string]bool{}
	for line := range strings.Lines(string(out)) {
		name, target, _ := strings.Cut(strings.TrimSpace(line), " ")
		if target != "" {
			return target, nil
		}
		found[name] = true
	}
	for _, name := range []string{"origin/main", "origin/master", "main", "master"} {
		if found[name] {
			return name, nil
		}
	}
	return "", nil
}

func copyFile(from, to string) (err error) {
	in, err := os.Open(from) //nolint:gosec // G304: the index git names.
	if err != nil {
		return fmt.Errorf("opening: %w", err)
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: a file in our own temporary folder.
	if err != nil {
		return fmt.Errorf("creating: %w", err)
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	if _, err := io.Copy(out, in); err != nil {
		return fmt.Errorf("copying: %w", err)
	}
	// Git takes a file changed after the index was written for changed, even
	// when its size and time say otherwise.
	info, err := in.Stat()
	if err != nil {
		return fmt.Errorf("reading the index's time: %w", err)
	}
	if err := os.Chtimes(to, info.ModTime(), info.ModTime()); err != nil {
		return fmt.Errorf("setting the copy's time: %w", err)
	}
	return nil
}
