package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
)

const (
	MethodReviewOpen  = "review/open"
	MethodReviewClose = "review/close"
)

// ErrRepoKind is a repo object this protocol version doesn't know, such as a
// URL; the server answers it with RepoKindUnsupported.
var ErrRepoKind = errors.New("repo must be {\"path\": ...}")

type ReviewID string

type OpenParams struct {
	RepoPath string
	// Fetch names a remote to fetch Base and Head from before resolving
	// them, or is empty to resolve them as the repository has them.
	Fetch     string
	Base      string
	Head      string
	Languages []string
	Ignore    []string
	// Previous is the head of the reviewer's last review: with it, nodes
	// and files say what changed since (ADR 0018).
	Previous string
}

var _ json.Marshaler = OpenParams{}

func (p OpenParams) MarshalJSON() ([]byte, error) {
	type previous struct {
		Head string `json:"head"`
	}
	var prev *previous
	if p.Previous != "" {
		prev = &previous{Head: p.Previous}
	}
	data, err := json.Marshal(struct {
		Repo      map[string]string `json:"repo"`
		Fetch     string            `json:"fetch,omitempty"`
		Base      string            `json:"base"`
		Head      string            `json:"head"`
		Languages []string          `json:"languages,omitempty"`
		Ignore    []string          `json:"ignore,omitempty"`
		Previous  *previous         `json:"previous,omitempty"`
	}{map[string]string{"path": p.RepoPath}, p.Fetch, p.Base, p.Head, p.Languages, p.Ignore, prev})
	if err != nil {
		return nil, fmt.Errorf("encoding review/open params: %w", err)
	}
	return data, nil
}

var _ json.Marshaler = OpenParams{}

func (p OpenParams) MarshalJSON() ([]byte, error) {
	data, err := json.Marshal(struct {
		Repo      map[string]string `json:"repo"`
		Fetch     string            `json:"fetch,omitempty"`
		Base      string            `json:"base"`
		Head      string            `json:"head"`
		Languages []string          `json:"languages,omitempty"`
		Ignore    []string          `json:"ignore,omitempty"`
	}{map[string]string{"path": p.RepoPath}, p.Fetch, p.Base, p.Head, p.Languages, p.Ignore})
	if err != nil {
		return nil, fmt.Errorf("encoding review/open params: %w", err)
	}
	return data, nil
}

func ParseOpenParams(raw json.RawMessage) (OpenParams, error) {
	var wire struct {
		Repo      *map[string]json.RawMessage `json:"repo"`
		Fetch     string                      `json:"fetch"`
		Base      *string                     `json:"base"`
		Head      *string                     `json:"head"`
		Languages []string                    `json:"languages"`
		Ignore    []string                    `json:"ignore"`
		Previous  *struct {
			Head string `json:"head"`
		} `json:"previous"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &wire); err != nil {
			return OpenParams{}, fmt.Errorf("decoding review/open params: %w", err)
		}
	}
	switch {
	case wire.Repo == nil:
		return OpenParams{}, fmt.Errorf("%w: repo", errMissingField)
	case wire.Base == nil:
		return OpenParams{}, fmt.Errorf("%w: base", errMissingField)
	case wire.Head == nil:
		return OpenParams{}, fmt.Errorf("%w: head", errMissingField)
	}
	rawPath, ok := (*wire.Repo)["path"]
	if !ok {
		return OpenParams{}, ErrRepoKind
	}
	var path string
	if err := json.Unmarshal(rawPath, &path); err != nil || path == "" {
		return OpenParams{}, errors.New("repo.path must be a non-empty string")
	}
	params := OpenParams{
		RepoPath:  path,
		Fetch:     wire.Fetch,
		Base:      *wire.Base,
		Head:      *wire.Head,
		Languages: wire.Languages,
		Ignore:    wire.Ignore,
	}
	if wire.Previous != nil {
		if wire.Previous.Head == "" {
			return OpenParams{}, fmt.Errorf("%w: previous.head", errMissingField)
		}
		params.Previous = wire.Previous.Head
	}
	return params, nil
}

type OpenResult struct {
	Review  ReviewID `json:"review"`
	Commits Commits  `json:"commits"`
	Files   []File   `json:"files"`
	Hunks   []Hunk   `json:"hunks"`
	Nodes   []Node   `json:"nodes"`
	Ignored []string `json:"ignored"`
}

type Commits struct {
	Base      string `json:"base"`
	Head      string `json:"head"`
	MergeBase string `json:"mergeBase"`
}

type File struct {
	Path     string     `json:"path"`
	OldPath  string     `json:"oldPath,omitempty"`
	Status   FileStatus `json:"status"`
	Binary   bool       `json:"binary,omitempty"`
	Language string     `json:"language,omitempty"`
	Hunks    []string   `json:"hunks"`
	// Test is true for a file its language calls a test file.
	Test bool `json:"test"`
	// Since says what changed since the previous review, when one was given.
	Since Since `json:"since,omitempty"`
}

// Since is what changed in a node or a file since a previous review
// (ADR 0018).
type Since string

const (
	SinceNew       Since = "new"
	SinceChanged   Since = "changed"
	SinceUnchanged Since = "unchanged"
)

type FileStatus string

const (
	FileAdded    FileStatus = "added"
	FileModified FileStatus = "modified"
	FileDeleted  FileStatus = "deleted"
	FileRenamed  FileStatus = "renamed"
	FileCopied   FileStatus = "copied"
)

type Hunk struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Old  Span   `json:"old"`
	New  Span   `json:"new"`
}

type Span struct {
	Start int `json:"start"`
	Count int `json:"count"`
}

type Node struct {
	ID      string     `json:"id"`
	Short   string     `json:"short"`
	Package string     `json:"package"`
	Kind    NodeKind   `json:"kind"`
	Status  NodeStatus `json:"status"`
	Path    string     `json:"path"`
	Lines   [2]int     `json:"lines"`
	// BaseLines are where a changed or deleted node was in the merge base.
	BaseLines *[2]int  `json:"baseLines,omitempty"`
	Hunks     []string `json:"hunks"`
	Test      bool     `json:"test"`
	Since     Since    `json:"since,omitempty"`
}

type NodeStatus string

const (
	NodeAdded   NodeStatus = "added"
	NodeChanged NodeStatus = "changed"
	NodeDeleted NodeStatus = "deleted"
	NodeContext NodeStatus = "context"
)

type NodeKind string

const (
	NodeFunction NodeKind = "function"
	NodeMethod   NodeKind = "method"
	NodeType     NodeKind = "type"
	NodeConst    NodeKind = "const"
	NodeVar      NodeKind = "var"
)

// ReviewParams are the params of a method that names only a review, such as
// review/close and review/commits.
type ReviewParams struct {
	Review ReviewID
}

func ParseReviewParams(raw json.RawMessage) (ReviewParams, error) {
	var wire struct {
		Review *ReviewID `json:"review"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &wire); err != nil {
			return ReviewParams{}, fmt.Errorf("decoding params: %w", err)
		}
	}
	if wire.Review == nil {
		return ReviewParams{}, fmt.Errorf("%w: review", errMissingField)
	}
	return ReviewParams{Review: *wire.Review}, nil
}
