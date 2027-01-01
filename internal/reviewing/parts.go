package reviewing

import (
	"slices"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// The parts of a review a page is told. docs/sessions.md describes them.
type (
	aboutPart struct {
		Title  string      `json:"title"`
		Pull   *pullPart   `json:"pull,omitempty"`
		Folder *folderPart `json:"folder,omitempty"`
		Status string      `json:"status"`
		Error  string      `json:"error,omitempty"`
		Done   int         `json:"done"`
		Total  int         `json:"total"`
		// Newer is true while a newer version opens behind this one.
		Newer    bool     `json:"newer"`
		Problems []string `json:"problems"`
	}
	pullPart struct {
		Host   string `json:"host"`
		Repo   string `json:"repo"`
		Number int    `json:"number"`
		URL    string `json:"url,omitempty"`
		Author string `json:"author,omitempty"`
		Base   string `json:"base,omitempty"`
		Head   string `json:"head,omitempty"`
		Body   string `json:"body,omitempty"`
		Checks string `json:"checks,omitempty"`
		State  string `json:"state,omitempty"`
	}
	folderPart struct {
		Path   string `json:"path"`
		Branch string `json:"branch,omitempty"`
		Trunk  string `json:"trunk,omitempty"`
		Scope  Scope  `json:"scope"`
	}
	outlinePart struct {
		Review  protocol.ReviewID   `json:"review"`
		Commits protocol.Commits    `json:"commits"`
		Files   []filePart          `json:"files"`
		Hunks   map[string]hunkPart `json:"hunks"`
		Nodes   map[string]nodePart `json:"nodes"`
		Paths   []pathPart          `json:"paths"`
		Groups  map[Group][]string  `json:"groups"`
		Hidden  []string            `json:"hidden"`
		Stops   []Stop              `json:"stops"`
		Callers map[string][]Site   `json:"callers"`
	}
	filePart struct {
		Path    string              `json:"path"`
		OldPath string              `json:"oldPath,omitempty"`
		Status  protocol.FileStatus `json:"status"`
		Binary  bool                `json:"binary,omitempty"`
		Hunks   []string            `json:"hunks"`
		Since   protocol.Since      `json:"since,omitempty"`
	}
	hunkPart struct {
		Old protocol.Span `json:"old"`
		New protocol.Span `json:"new"`
	}
	nodePart struct {
		Short     string              `json:"short"`
		File      string              `json:"file"`
		Kind      protocol.NodeKind   `json:"kind"`
		Status    protocol.NodeStatus `json:"status"`
		Lines     [2]int              `json:"lines"`
		BaseLines *[2]int             `json:"baseLines,omitempty"`
		Hunks     []string            `json:"hunks"`
		Condition string              `json:"condition,omitempty"`
		Since     protocol.Since      `json:"since,omitempty"`
	}
	pathPart struct {
		ID        string              `json:"id"`
		Name      string              `json:"name"`
		Rows      []rowPart           `json:"rows"`
		Tests     []protocol.TestCall `json:"tests"`
		Untested  []string            `json:"untested"`
		Truncated bool                `json:"truncated,omitempty"`
	}
	rowPart struct {
		Kind  string   `json:"kind"`
		At    int      `json:"at"`
		Node  string   `json:"node"`
		Depth int      `json:"depth"`
		Join  bool     `json:"join,omitempty"`
		Type  bool     `json:"type,omitempty"`
		Count int      `json:"count,omitempty"`
		Chain []string `json:"chain,omitempty"`
	}
	marksPart struct {
		Seen  []string     `json:"seen"`
		Place *store.Place `json:"place,omitempty"`
	}
)

// tell sends every part that changed since it was last sent.
func (s *Session) tell() {
	parts := map[string]any{"about": s.about(), "settings": settingsOf(s.cfg)}
	if s.pull != nil {
		parts["threads"] = s.threads()
	}
	if v := s.shown; v != nil {
		v.State, v.Pull = s.state, s.pull
		parts["marks"], parts["drafts"], parts["ai"] = s.marks(), s.drafts(), s.ai()
		parts["notes"], parts["facts"] = s.notes(), s.facts()
		if len(s.commits) > 0 {
			parts["commits"] = s.commitsPart()
		}
		if !v.told {
			v.told = true
			parts["outline"] = v.outline()
		}
	}
	for _, name := range []string{"settings", "about", "outline", "marks", "commits", "threads", "drafts", "notes", "facts", "ai"} {
		if part, ok := parts[name]; ok {
			s.teller.say(name, part)
		}
	}
}

func (s *Session) about() aboutPart {
	out := aboutPart{Status: "opening", Error: s.failure, Newer: s.opening || s.next != nil, Problems: []string{}}
	switch v := s.shown; {
	case v == nil && s.failure != "":
		out.Status = "failed"
	case v == nil:
		out.Newer = false
	case v.final:
		out.Status = "ready"
	default:
		out.Status = "loading"
		if p := v.progress; p != nil {
			out.Status, out.Done, out.Total = string(p.Phase), p.Done, p.Total
		}
	}
	for _, name := range []string{"state", "save", "open", "pull", "folder", "commits"} {
		if what, ok := s.problems[name]; ok {
			out.Problems = append(out.Problems, what)
		}
	}
	if v := s.shown; v != nil {
		if v.failed != "" {
			out.Problems = append(out.Problems, "The call paths couldn't be found: "+v.failed)
		}
		if v.Paths != nil {
			for _, f := range v.Paths.Failed {
				out.Problems = append(out.Problems, "The "+f.Language+" call paths couldn't be found: "+f.Reason)
			}
			for _, i := range v.Paths.Incomplete {
				out.Problems = append(out.Problems, "Some "+i.Language+" callers may be missing: "+i.Reason)
			}
		}
	}
	if s.opts.Folder != "" {
		out.Title = s.folder.Branch
		out.Folder = &folderPart{Path: s.opts.Folder, Branch: s.folder.Branch, Trunk: s.folder.Trunk, Scope: s.scope}
		return out
	}
	p := s.opts.Pull
	out.Pull = &pullPart{Host: p.Host, Repo: p.Repo, Number: p.Number}
	switch {
	case s.pull != nil:
		out.Title = s.pull.Title
		out.Pull.URL, out.Pull.Author, out.Pull.Base, out.Pull.Head = s.pull.URL, s.pull.Author, s.pull.BaseRef, s.pull.HeadRef
		out.Pull.Body, out.Pull.Checks, out.Pull.State = s.pull.Body, s.pull.Checks, s.pull.State
	case s.stored != nil:
		out.Title, out.Pull.URL, out.Pull.Author, out.Pull.Body = s.stored.Title, s.stored.URL, s.stored.Author, s.stored.Body
	}
	return out
}

func (s *Session) marks() marksPart {
	out := marksPart{Seen: []string{}}
	for id := range s.state.Seen {
		if _, ok := s.shown.Hunks[id]; ok {
			out.Seen = append(out.Seen, id)
		}
	}
	slices.Sort(out.Seen)
	if s.state.Place != (store.Place{}) {
		out.Place = &s.state.Place
	}
	return out
}

func (v *version) outline() outlinePart {
	o := v.Opened
	out := outlinePart{
		Review: o.Review, Commits: o.Commits, Files: []filePart{}, Hunks: map[string]hunkPart{}, Nodes: map[string]nodePart{},
		Paths: []pathPart{}, Groups: v.FileGroups(), Hidden: append([]string{}, o.Ignored...), Stops: append([]Stop{}, v.Stops()...), Callers: map[string][]Site{},
	}
	for _, f := range o.Files {
		out.Files = append(out.Files, filePart{Path: f.Path, OldPath: f.OldPath, Status: f.Status, Binary: f.Binary, Hunks: f.Hunks, Since: f.Since})
	}
	for id, h := range v.Hunks {
		out.Hunks[id] = hunkPart{Old: h.Old, New: h.New}
	}
	for id, n := range v.Nodes {
		out.Nodes[id] = nodePart{
			Short: v.Short(id), File: n.Path, Kind: n.Kind, Status: n.Status, Lines: n.Lines, BaseLines: n.BaseLines,
			Hunks: n.Hunks, Condition: n.Condition, Since: n.Since,
		}
		if callers := v.Callers(id); len(callers) > 0 {
			out.Callers[id] = callers
		}
	}
	kinds := map[RowKind]string{NodeRow: "node", GroupRow: "group", ChainRow: "chain"}
	for _, p := range v.PathList() {
		part := pathPart{ID: p.ID, Name: v.PathName(p), Rows: []rowPart{}, Tests: p.Tests, Untested: p.Untested, Truncated: p.Truncated}
		for _, row := range v.CallRows(p) {
			part.Rows = append(part.Rows, rowPart{
				Kind: kinds[row.Kind], At: row.At, Node: row.Row.Node, Depth: row.Row.Depth, Join: row.Row.Join,
				Type: row.ChangedType, Count: row.Count, Chain: row.Chain,
			})
		}
		out.Paths = append(out.Paths, part)
	}
	return out
}
