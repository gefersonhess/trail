package core

import (
	"cmp"
	"math"
	"regexp"
	"slices"
)

// NodeID is a language id and a qualified name, such as go:internal/api.CreateUser,
// so the same function has the same id in every version and every review.
type NodeID string

type NodeStatus int

const (
	NodeStatusUnknown NodeStatus = iota
	NodeAdded
	NodeChanged
	NodeDeleted
	// NodeContext is an unchanged function a path passes through.
	NodeContext
)

func (s NodeStatus) String() string {
	switch s {
	case NodeStatusUnknown:
		return "unknown"
	case NodeAdded:
		return "added"
	case NodeChanged:
		return "changed"
	case NodeDeleted:
		return "deleted"
	case NodeContext:
		return "context"
	}
	return "unknown"
}

// Kind is what a declaration declares.
type Kind int

const (
	KindUnknown Kind = iota
	KindFunction
	KindMethod
	KindType
	KindConst
	KindVar
)

func (k Kind) String() string {
	switch k {
	case KindUnknown:
		return "unknown"
	case KindFunction:
		return "function"
	case KindMethod:
		return "method"
	case KindType:
		return "type"
	case KindConst:
		return "const"
	case KindVar:
		return "var"
	}
	return "unknown"
}

// Callable is true for functions and methods: what calls other code and can
// be called.
func (k Kind) Callable() bool {
	return k == KindFunction || k == KindMethod
}

// RunsWhen is when a declaration's code runs, which says what reaches it.
type RunsWhen int

const (
	// RunsWhenCalled is a function's, and anything with no code.
	RunsWhenCalled RunsWhen = iota
	// RunsOnItsOwn is code nothing in the program calls, such as a block that
	// runs when its class loads.
	RunsOnItsOwn
	// RunsWhenUsed is a value that holds code, such as a lambda in a field:
	// what uses the value reaches it.
	RunsWhenUsed
)

// Position is a place in a file: a line, and a column counted in bytes
// from the start of the line.
type Position struct {
	Line   Line
	Column int
}

// LineAt is the line of a parser's row, which counts from 0. It is false for
// one no Line can hold.
func LineAt(row uint) (Line, bool) {
	if row >= math.MaxInt32 {
		return 0, false
	}
	return Line(row) + 1, true
}

// PositionAt is the Position of a parser's row and column, which count from 0.
func PositionAt(row, column uint) (Position, bool) {
	line, ok := LineAt(row)
	if !ok || column >= math.MaxInt32 {
		return Position{}, false
	}
	return Position{Line: line, Column: int(column)}, true
}

// Function is a declaration a language found in one version of a file: a
// function or method, or a top-level type, constant or variable. NameAt is where its name is, which is where a language server is
// asked about it.
type Function struct {
	ID NodeID
	// Name is the id without what only tells functions of one name apart: a
	// build condition, or an overload's parameters. It is empty when the id
	// has nothing of the kind.
	Name    NodeID
	Short   string
	Package string
	Kind    Kind
	Start   Line
	End     Line
	NameAt  Position
	Runs    RunsWhen
	// Condition is what the build needs for the function to be in it, as its
	// language writes it: a Go file's build tags, a Rust item's cfg. It is
	// empty for one every build has. An id says which of several conditional
	// functions of one name it is.
	Condition string
	// Test is true for a test, or code only tests build, as its language
	// tells them apart: a Go _test.go file, a Rust #[test] function.
	Test bool
	// Public is true when it is part of its package's public API, as its
	// language says: a Go name with a capital letter, Rust's pub.
	Public bool
	// Signature is the declaration's text up to its body, on one line.
	Signature string
}

// Node is a declaration in a review: where it is, and how the change affects it.
// A deleted node is where it was in the base; any other, where it is in the
// head.
type Node struct {
	ID      NodeID
	Short   string
	Package string
	Kind    Kind
	Path    string
	Start   Line
	End     Line
	NameAt  Position
	// Runs and Condition are the declaration's, as in Function.
	Runs      RunsWhen
	Condition string
	Status    NodeStatus
	// Hunks are the hunks that touch the node, in diff order: what a reviewer
	// must see before the node counts as reviewed.
	Hunks []HunkID
	// BaseStart and BaseEnd are where the node was in the base: set for a
	// changed node, the same as Start and End for a deleted one, and zero for
	// an added or context node.
	BaseStart, BaseEnd Line
	// Test is true when the node is in a test file.
	Test bool
	// Public and Signature are the declaration's, as in Function.
	// BaseSignature is a changed node's signature in the base.
	Public        bool
	Signature     string
	BaseSignature string
}

// ServerSpec is how to start a language's server, described as data so the
// language package never depends on the client that runs it.
type ServerSpec struct {
	// Command is empty for a language that has a server only with RunBuild.
	// RunBuild then has BuildFiles, and no file is in a project without it.
	Command string
	Args    []string
	// NotInBuild is in the server's error for a file its build leaves out.
	NotInBuild string
	// InitOptions is what initialize sends as initializationOptions.
	InitOptions map[string]any
	// DataFlag is the flag that gives the server a folder for its own data,
	// for one that otherwise keeps some for every workspace it ever saw.
	DataFlag string
	// BuildFiles are the names of the files a server learns a project from,
	// such as pom.xml, for one that finds nothing in a project it couldn't
	// read. It reports what is wrong with them as diagnostics.
	BuildFiles []string
	// ReloadFiles are patterns for the names of other files that change what
	// the server reads from a project, and that it only reads when it starts.
	ReloadFiles []string
	// ListProjects is the command that lists the folders of the projects the
	// server has read, for one that doesn't say when it couldn't read one.
	ListProjects string
	// Agent is a library the server has to be started with to understand the
	// projects that use it, or nil for a server with none.
	Agent *ServerAgent
	// Exit explains why the server stopped, or is nil for one that says so on
	// stderr.
	Exit *ServerExit
	// LeaveOut are names of files and folders the server never gets, in any
	// folder: ones that would have it start a program from the repository.
	LeaveOut []string
	// Unseen says why this server may miss callers in any repository, or is
	// empty for one that doesn't.
	Unseen string
	// Libraries lists the folders on this machine that hold code of others,
	// such as the standard library, which a definition may lie in.
	Libraries func() []string
	// RunBuild is the server to use instead where the reviewer lets trail run
	// the repository's own build, or nil where that changes nothing.
	RunBuild *ServerSpec
}

// ServerExit finds the reason in the log of a server that keeps it there. Log
// matches what the server prints as it stops, with the log's path as its
// group. When Cause matches the log, Reason is why, with Cause's groups as $1,
// $2 and so on.
type ServerExit struct {
	Log    *regexp.Regexp
	Cause  *regexp.Regexp
	Reason string
}

// ServerAgent is a library that changes what a project's code means, such as
// Lombok, which adds methods the source doesn't have. The project's own copy
// is used, and only the server can say where that is.
type ServerAgent struct {
	// ListClasspath is the command that lists a project's libraries.
	ListClasspath string
	// Jar is the pattern of the library's file name.
	Jar string
	// Arg goes right before the library's path, as one more argument.
	Arg string
}

// PathChange is a file that changed in a directory holding an export, as a
// language server is told about it.
type PathChange struct {
	Path string
	Kind PathChangeKind
}

type PathChangeKind int

const (
	PathChangeUnknown PathChangeKind = iota
	PathCreated
	PathChanged
	PathDeleted
)

// ChangedNodes finds the functions a file's hunks touch. base and head are
// the functions in each version of the file; either is empty when the file
// doesn't exist on that side. A function a hunk touches on either side is
// changed if it exists in both versions, added if only in the head, deleted if
// only in the base. Nodes come in head order, deleted ones last in base order.
func ChangedNodes(file File, base, head []Function) []Node {
	base = followVariants(base, head)
	touched := map[NodeID][]HunkID{}
	touch := func(id NodeID, hunk HunkID) {
		if !slices.Contains(touched[id], hunk) {
			touched[id] = append(touched[id], hunk)
		}
	}
	for _, hunk := range file.Hunks {
		for _, f := range base {
			if overlaps(f, hunk.Old) {
				touch(f.ID, hunk.ID)
			}
		}
		for _, f := range head {
			if overlaps(f, hunk.New) {
				touch(f.ID, hunk.ID)
			}
		}
	}

	inBase := map[NodeID]Function{}
	for _, f := range base {
		if _, ok := inBase[f.ID]; !ok {
			inBase[f.ID] = f
		}
	}
	var nodes []Node
	seen := map[NodeID]bool{}
	for _, f := range head {
		if len(touched[f.ID]) == 0 || seen[f.ID] {
			continue
		}
		seen[f.ID] = true
		status := NodeAdded
		old, changed := inBase[f.ID]
		if changed {
			status = NodeChanged
		}
		node := nodeOf(f, file.Path, status)
		node.Hunks = touched[f.ID]
		if changed {
			node.BaseStart, node.BaseEnd = old.Start, old.End
			node.BaseSignature = old.Signature
		}
		nodes = append(nodes, node)
	}
	var deleted []Node
	for _, f := range base {
		if len(touched[f.ID]) == 0 || seen[f.ID] {
			continue
		}
		seen[f.ID] = true
		node := nodeOf(f, file.OldPath, NodeDeleted)
		node.Hunks = touched[f.ID]
		node.BaseStart, node.BaseEnd = f.Start, f.End
		deleted = append(deleted, node)
	}

	byStart := func(a, b Node) int { return cmp.Compare(a.Start, b.Start) }
	slices.SortStableFunc(nodes, byStart)
	slices.SortStableFunc(deleted, byStart)
	return append(nodes, deleted...)
}

// followVariants gives a base function the id it has in the head when only
// what tells it from others of its name is different there. Without this it
// would be deleted and added.
func followVariants(base, head []Function) []Function {
	gone, added := onlyIn(base, head), onlyIn(head, base)
	out := slices.Clone(base)
	for i, f := range out {
		name := cmp.Or(f.Name, f.ID)
		if len(gone[name]) == 1 && len(added[name]) == 1 && gone[name][0] == f.ID {
			out[i].ID = added[name][0]
		}
	}
	return out
}

// onlyIn maps each name to the ids in fns that others doesn't have.
func onlyIn(fns, others []Function) map[NodeID][]NodeID {
	ids := map[NodeID]bool{}
	for _, f := range others {
		ids[f.ID] = true
	}
	out := map[NodeID][]NodeID{}
	for _, f := range fns {
		name := cmp.Or(f.Name, f.ID)
		if !ids[f.ID] && !slices.Contains(out[name], f.ID) {
			out[name] = append(out[name], f.ID)
		}
	}
	return out
}

func overlaps(f Function, s Span) bool {
	if s.Count == 0 {
		return false
	}
	last := s.Start + Line(s.Count) - 1
	return s.Start <= f.End && last >= f.Start
}

func nodeOf(f Function, path string, status NodeStatus) Node {
	return Node{
		ID:        f.ID,
		Short:     f.Short,
		Package:   f.Package,
		Kind:      f.Kind,
		Path:      path,
		Start:     f.Start,
		End:       f.End,
		NameAt:    f.NameAt,
		Runs:      f.Runs,
		Condition: f.Condition,
		Status:    status,
		Test:      f.Test,
		Public:    f.Public,
		Signature: f.Signature,
	}
}
