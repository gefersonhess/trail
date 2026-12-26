package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/gefersonhess/trail/internal/core"
)

// checkoutRef keeps the commit Checkout last put in the work tree, to tell
// whether someone has worked there since.
const checkoutRef = "refs/trail/head"

// Checkout puts branch at head in a work tree of its own at dir, whose origin
// is remote. It is a clone, not a worktree of r: a fetch into r could not move
// a branch that a worktree has checked out. When dir is there already, it moves
// to head only if nobody has changed or committed anything in it.
func (r *Repo) Checkout(ctx context.Context, dir, remote, branch string, head core.Commit) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); errors.Is(err, fs.ErrNotExist) {
		return r.newCheckout(ctx, dir, remote, branch, head)
	}
	if _, err := run(ctx, dir, "fetch", "--quiet", "--no-tags", "--prune", r.root, "+refs/heads/*:refs/remotes/origin/*"); err != nil {
		return fmt.Errorf("fetching the branches: %w", err)
	}
	if _, err := run(ctx, dir, "fetch", "--quiet", "--no-tags", r.root, string(head)); err != nil {
		return fmt.Errorf("fetching the head: %w", err)
	}
	changed, err := run(ctx, dir, "status", "--porcelain")
	if err != nil {
		return fmt.Errorf("looking for changes: %w", err)
	}
	at, err := run(ctx, dir, "rev-parse", "HEAD", checkoutRef)
	if err != nil {
		return fmt.Errorf("reading the checked out commit: %w", err)
	}
	now, put, _ := strings.Cut(strings.TrimSpace(string(at)), "\n")
	if len(changed) > 0 || now != put || now == string(head) {
		return nil
	}
	if _, err := run(ctx, dir, "reset", "--quiet", "--hard", string(head)); err != nil {
		return fmt.Errorf("moving to the new head: %w", err)
	}
	return keepCheckout(ctx, dir, head)
}

func (r *Repo) newCheckout(ctx context.Context, dir, remote, branch string, head core.Commit) (err error) {
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("creating the checkouts folder: %w", err)
	}
	making, err := os.MkdirTemp(parent, ".making-")
	if err != nil {
		return fmt.Errorf("creating the checkout: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(making)) }()
	if _, err := run(ctx, parent, "clone", "--quiet", "--no-checkout", "--no-tags", r.root, making); err != nil {
		return fmt.Errorf("cloning: %w", err)
	}
	for _, step := range [][]string{
		{"remote", "set-url", "origin", remote},
		{"fetch", "--quiet", "--no-tags", r.root, string(head)},
		{"checkout", "--quiet", "--no-track", "-B", branch, string(head)},
	} {
		if _, err := run(ctx, making, step...); err != nil {
			return fmt.Errorf("git %s: %w", step[0], err)
		}
	}
	if err := keepCheckout(ctx, making, head); err != nil {
		return err
	}
	if err := os.Rename(making, dir); err != nil {
		return fmt.Errorf("putting the checkout in place: %w", err)
	}
	return nil
}

func keepCheckout(ctx context.Context, dir string, head core.Commit) error {
	if _, err := run(ctx, dir, "update-ref", checkoutRef, string(head)); err != nil {
		return fmt.Errorf("keeping the checked out commit: %w", err)
	}
	return nil
}
