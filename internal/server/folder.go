package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gefersonhess/trail/internal/git"
	"github.com/gefersonhess/trail/internal/protocol"
)

func (s *session) folder(ctx context.Context, raw json.RawMessage) (any, error) {
	params, err := protocol.ParseFolderParams(raw)
	if err != nil {
		return nil, protocol.NewError(protocol.InvalidParams, err.Error())
	}
	if !s.client.opensFolder(params.Path) {
		return nil, protocol.NewError(protocol.RepoKindUnsupported, notThisFolder)
	}
	repo, err := git.Open(ctx, params.Path)
	if errors.Is(err, git.ErrNotRepository) {
		return nil, protocol.NewError(protocol.RepoNotFound, "not a git repository: "+params.Path)
	}
	if err != nil {
		return nil, fmt.Errorf("opening the folder: %w", stopped(ctx, err))
	}
	f, err := repo.Folder(ctx)
	if errors.Is(err, git.ErrUnknownRevision) {
		return nil, protocol.NewError(protocol.CommitNotFound, "nothing is committed in "+params.Path+" yet")
	}
	if err != nil {
		return nil, fmt.Errorf("reading the folder: %w", stopped(ctx, err))
	}
	return protocol.FolderResult{Head: string(f.Head), Snapshot: string(f.Snapshot), Branch: f.Branch, Trunk: f.Trunk}, nil
}

const notThisFolder = "this server opens pull requests, not folders"

// opensFolder reports whether the session may open the repository at path.
func (c Client) opensFolder(path string) bool {
	return c.Pulls == nil || c.Folder != "" && path == c.Folder
}
