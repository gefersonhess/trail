package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
)

const MethodFolderRead = "folder/read"

var errNoFolder = errors.New("repo.path must name a folder")

// FolderResult is where a work tree stands. Snapshot is a commit of its files
// as they are now, which review/open takes as a head: Head itself when
// nothing is uncommitted.
type FolderResult struct {
	Head     string `json:"head"`
	Snapshot string `json:"snapshot"`
	// Branch is empty when no branch is checked out.
	Branch string `json:"branch,omitempty"`
	// Trunk is the branch others start from, such as origin/main, or empty
	// when the repository has none.
	Trunk string `json:"trunk,omitempty"`
}

type FolderParams struct {
	Path string
}

func (p FolderParams) MarshalJSON() ([]byte, error) {
	data, err := json.Marshal(map[string]any{"repo": map[string]string{"path": p.Path}})
	if err != nil {
		return nil, fmt.Errorf("encoding the folder: %w", err)
	}
	return data, nil
}

func ParseFolderParams(raw json.RawMessage) (FolderParams, error) {
	var wire struct {
		Repo struct {
			Path string `json:"path"`
		} `json:"repo"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return FolderParams{}, fmt.Errorf("reading params: %w", err)
	}
	if wire.Repo.Path == "" {
		return FolderParams{}, errNoFolder
	}
	return FolderParams{Path: wire.Repo.Path}, nil
}
