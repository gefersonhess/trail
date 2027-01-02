package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gefersonhess/trail/internal/protocol"
)

// defaultRecheck is how long a person who lost access to a repository can
// keep reading a review they have open.
const defaultRecheck = 15 * time.Minute

// Pulls reaches pull requests as the person a session belongs to.
type Pulls interface {
	// Commits asks the pull request's host for its base and head. The answer
	// is the only proof that the person may read the repository. A refusal is
	// a protocol.ErrorObject with NoAccess, and any other error means the
	// host gave no answer.
	Commits(ctx context.Context, pull protocol.PullRequest) (base, head string, err error)
	// Clone returns a repository on disk that has commits. Call it only after
	// Commits.
	Clone(ctx context.Context, pull protocol.PullRequest, commits ...string) (dir string, err error)
}

// access is what an open review's person was last known to be allowed.
type access struct {
	pull protocol.PullRequest
	// turn is held while one request reads or renews checked, so the others
	// wait for its answer instead of asking too.
	turn    chan struct{}
	checked time.Time
}

// locate turns a pull request into a folder and two commits. A session with
// Pulls opens nothing else.
func (s *session) locate(ctx context.Context, params protocol.OpenParams) (protocol.OpenParams, *access, error) {
	switch {
	case s.client.Pulls == nil && params.Pull == nil:
		return params, nil, nil
	case s.client.Pulls == nil:
		return params, nil, protocol.NewError(protocol.RepoKindUnsupported, "this server opens folders, not pull requests by name")
	case params.Pull == nil && !s.client.opensFolder(params.RepoPath):
		return params, nil, protocol.NewError(protocol.RepoKindUnsupported, notThisFolder)
	case params.RunBuild:
		return params, nil, protocol.NewError(protocol.InvalidParams, "this server doesn't run builds")
	case params.Pull == nil && params.Fetch != "":
		return params, nil, protocol.NewError(protocol.InvalidParams, "this server fetches only pull requests")
	case params.Pull == nil:
		return params, nil, nil
	}
	checked := time.Now()
	base, head, err := s.client.Pulls.Commits(ctx, *params.Pull)
	if err != nil {
		return params, nil, unanswered(*params.Pull, err)
	}
	if params.Head == "" {
		params.Base, params.Head = base, head
	}
	if params.RepoPath, err = s.client.Pulls.Clone(ctx, *params.Pull, base, head); err != nil {
		return params, nil, protocol.NewError(protocol.FetchFailed, err.Error())
	}
	return params, &access{pull: *params.Pull, turn: make(chan struct{}, 1), checked: checked}, nil
}

// review is the open review id names, once its person is known to still have
// access to it.
func (s *session) review(ctx context.Context, id protocol.ReviewID) (*review, error) {
	rv, ok := s.reviews.get(id)
	if !ok {
		return nil, protocol.NewError(protocol.ReviewNotFound, "no open review "+string(id))
	}
	if rv.access == nil {
		return rv, nil
	}
	select {
	case rv.access.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting for the access check: %w", ctx.Err())
	}
	defer func() { <-rv.access.turn }()
	now := time.Now()
	if now.Sub(rv.access.checked) < s.server.recheck {
		return rv, nil
	}
	if _, _, err := s.client.Pulls.Commits(ctx, rv.access.pull); err != nil {
		var refused protocol.ErrorObject
		if errors.As(err, &refused) && refused.Code == protocol.NoAccess {
			s.reviews.remove(id)
		}
		return nil, unanswered(rv.access.pull, err)
	}
	rv.access.checked = now
	return rv, nil
}

// unanswered is err as the client sees it: the refusal, or that the host
// couldn't say.
func unanswered(pull protocol.PullRequest, err error) error {
	var refused protocol.ErrorObject
	if errors.As(err, &refused) || errors.Is(err, context.Canceled) {
		return err
	}
	return protocol.NewError(protocol.FetchFailed, fmt.Sprintf("%s didn't say whether you may read %s: %v", pull.Host, pull.Repo, err))
}
