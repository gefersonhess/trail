package core

// Commit is a full git object id.
type Commit string

// CommitInfo describes a commit in a list of them. Date is the committer
// date in strict ISO 8601, as git writes it.
type CommitInfo struct {
	ID      Commit
	Short   string
	Subject string
	Author  string
	Date    string
	// Merge says it has more than one parent.
	Merge bool
}

// Line is a 1-based line number.
type Line int

// Span is a run of lines in one version of a file. A Count of 0 means the
// hunk has no lines on that side; Start is then the line just before the
// change, 0 at the top of the file.
type Span struct {
	Start Line
	Count int
}

// HunkID names a hunk by its file and the lines it removes and adds, not by
// where it sits, so the same change keeps its id when a review is reopened
// on newer commits.
type HunkID string

// Hunk is one contiguous change: Old in the base, New in the head.
type Hunk struct {
	ID  HunkID
	Old Span
	New Span
}

// FileStatus is what happened to a file between the base and the head. Its
// zero value, FileStatusUnknown, means the diff didn't say.
type FileStatus int

const (
	FileStatusUnknown FileStatus = iota
	FileAdded
	FileModified
	FileDeleted
	FileRenamed
	FileCopied
)

// String names the status in lowercase, as in logs: FileRenamed gives
// "renamed".
func (s FileStatus) String() string {
	switch s {
	case FileStatusUnknown:
		return "unknown"
	case FileAdded:
		return "added"
	case FileModified:
		return "modified"
	case FileDeleted:
		return "deleted"
	case FileRenamed:
		return "renamed"
	case FileCopied:
		return "copied"
	}
	return "unknown"
}

// File is one changed file. Path is where it is in the head, or in the base
// when it was deleted. OldPath is where it was in the base: empty for an added
// file, the same as Path unless it was renamed or copied.
type File struct {
	Path    string
	OldPath string
	Status  FileStatus
	Binary  bool
	Hunks   []Hunk
}
