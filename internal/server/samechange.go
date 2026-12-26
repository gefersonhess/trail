package server

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/difftastic"
	"github.com/gefersonhess/trail/internal/git"
)

// SameChange reports whether a pull request changes the same thing at two of
// its heads: a push that only merged or rebased onto the base, or only
// reformatted code, leaves its change the same (ADR 0043). dir is a
// repository that has the commits, and base any commit of the base branch
// that the newer head is on.
func SameChange(ctx context.Context, dir, base, before, after string) (bool, error) {
	repo, err := git.Open(ctx, dir)
	if err != nil {
		return false, fmt.Errorf("opening the repository: %w", err)
	}
	commits := make([]core.Commit, 0, 3)
	for _, rev := range []string{base, before, after} {
		c, err := repo.Resolve(ctx, rev)
		if err != nil {
			return false, fmt.Errorf("finding commit %s: %w", rev, err)
		}
		commits = append(commits, c)
	}
	was, err := changeAt(ctx, repo, commits[0], commits[1])
	if err != nil {
		return false, err
	}
	now, err := changeAt(ctx, repo, commits[0], commits[2])
	if err != nil {
		return false, err
	}
	for path := range was.files {
		if _, ok := now.files[path]; !ok {
			now.files[path] = core.File{}
		}
	}
	for path := range now.files {
		same, err := sameFile(ctx, was, now, path)
		if err != nil || !same {
			return false, err
		}
	}
	return true, nil
}

// change is what head changed since it forked from its base.
type change struct {
	repo  *git.Repo
	head  core.Commit
	files map[string]core.File
}

func changeAt(ctx context.Context, repo *git.Repo, base, head core.Commit) (change, error) {
	fork, err := repo.MergeBase(ctx, base, head)
	if err != nil {
		return change{}, fmt.Errorf("finding where the pull request forked: %w", err)
	}
	files, err := repo.Diff(ctx, fork, head)
	if err != nil {
		return change{}, fmt.Errorf("reading what the pull request changed: %w", err)
	}
	return changeOf(repo, head, files), nil
}

func changeOf(repo *git.Repo, head core.Commit, files []core.File) change {
	c := change{repo: repo, head: head, files: map[string]core.File{}}
	for _, f := range files {
		c.files[f.Path] = f
	}
	return c
}

// sameFile reports whether both changes do the same to the file at path: the
// same lines, wherever they are, or versions that differ in formatting only.
func sameFile(ctx context.Context, was, now change, path string) (bool, error) {
	a, inOld := was.files[path]
	b := now.files[path]
	oldText, err := was.read(ctx, path)
	if err != nil {
		return false, err
	}
	newText, err := now.read(ctx, path)
	if err != nil {
		return false, err
	}
	if bytes.Equal(oldText, newText) && (oldText == nil) == (newText == nil) {
		return true, nil
	}
	sameHunk := func(x, y core.Hunk) bool { return x.ID == y.ID }
	if inOld && !a.Binary && !b.Binary && a.Status == b.Status && a.OldPath == b.OldPath && slices.EqualFunc(a.Hunks, b.Hunks, sameHunk) {
		return true, nil
	}
	if oldText == nil || newText == nil || a.Binary || b.Binary || max(len(oldText), len(newText)) > maxFileBytes {
		return false, nil
	}
	d, err := difftastic.Diff(ctx, core.File{Path: path, OldPath: path, Status: core.FileModified}, oldText, newText)
	if err != nil {
		// Without difftastic's word that it is formatting, it is a change.
		return false, nil //nolint:nilerr // see above.
	}
	return len(d.OldChanges) == 0 && len(d.NewChanges) == 0, nil
}

// read is the file at path in the head, or nil when it isn't there.
func (c change) read(ctx context.Context, path string) ([]byte, error) {
	return readAt(ctx, c.repo, c.head, path)
}
