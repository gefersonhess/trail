package reviewing

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// Material is what an agent is told of a review besides its code: what it is
// of, what it does to the public API, and its paths.
func (r *Review) Material(title string, projections *protocol.ProjectionsResult, missed Missed) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Review: %s\n", title)
	if r.Pull != nil && strings.TrimSpace(r.Pull.Body) != "" {
		fmt.Fprintf(&b, "\nThe pull request's description:\n%s\n", strings.TrimSpace(r.Pull.Body))
	}
	if projections != nil {
		if data, err := json.Marshal(projections); err == nil {
			fmt.Fprintf(&b, "\nWhat the change does to the public API and the dependencies:\n%s\n", data)
		}
	}
	b.WriteString(missed.Material())
	if paths := r.PathList(); len(paths) > 0 {
		b.WriteString("\nPaths from entry points to the changed functions:\n")
		for _, p := range paths {
			fmt.Fprintf(&b, "- %s\n%s\n", r.PathName(p), r.PathTree(p))
		}
	}
	return b.String()
}

// PathTree is p's calls as text, each function under its caller.
func (r *Review) PathTree(p protocol.Path) string {
	names := make([]string, 0, len(p.Rows))
	for _, row := range p.Rows {
		n := r.Nodes[row.Node]
		names = append(names, strings.Repeat("  ", row.Depth)+n.Short+" ("+string(n.Status)+")")
	}
	return strings.Join(names, "\n")
}

// PathGraph is p's functions, each once, and the calls between them as text.
func (r *Review) PathGraph(p protocol.Path) string {
	var b strings.Builder
	number := map[string]int{}
	b.WriteString("Functions:\n")
	for _, row := range p.Rows {
		n := r.Nodes[row.Node]
		if _, had := number[n.ID]; had {
			continue
		}
		number[n.ID] = len(number) + 1
		status := string(n.Status)
		if n.Status == protocol.NodeContext {
			status = "not changed"
		}
		fmt.Fprintf(&b, "%d. %s (%s) %s:%d\n", number[n.ID], n.Short, status, n.Path, n.Lines[0])
	}
	b.WriteString("Calls:\n")
	for _, e := range p.Edges {
		if number[e.From] == 0 || number[e.To] == 0 {
			continue
		}
		fmt.Fprintf(&b, "%d calls %d", number[e.From], number[e.To])
		if e.Status == protocol.EdgeAdded {
			b.WriteString(" (new)")
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// Unified writes lines as unified ones with their line numbers.
func Unified(lines []Line) string {
	var b strings.Builder
	for _, l := range lines {
		switch l.Kind {
		case LineAdded:
			fmt.Fprintf(&b, "+%5d %s\n", l.New, l.Text)
		case LineDeleted:
			fmt.Fprintf(&b, "-%5d %s\n", l.Old, l.Text)
		case LineSame:
			fmt.Fprintf(&b, " %5d %s\n", l.New, l.Text)
		}
	}
	return b.String()
}

// ThreadLabel names a thread by its place.
func ThreadLabel(t forge.Thread) string {
	label := "thread · " + t.Path
	if t.Line > 0 {
		label += fmt.Sprintf(":%d", t.Line)
	}
	return label
}

// ThreadText is what was said in a thread.
func ThreadText(t forge.Thread) string {
	said := make([]string, 0, len(t.Comments))
	for _, c := range t.Comments {
		said = append(said, c.Author+": "+strings.TrimSpace(strings.ReplaceAll(c.Body, "\r\n", "\n")))
	}
	return strings.Join(said, "\n\n")
}

// OpenFindings are the last answer's findings the reviewer hasn't acted on.
func (r *Review) OpenFindings() []store.Finding {
	if r.State.AI == nil {
		return nil
	}
	var out []store.Finding
	for _, f := range r.State.AI.Findings {
		if _, done := r.State.Findings[f.ID]; !done {
			out = append(out, f)
		}
	}
	return out
}

// FindingWhere names a finding by its place.
func FindingWhere(f store.Finding) string {
	switch {
	case f.EndLine > f.Line:
		return fmt.Sprintf("%s:%d-%d", f.Path, f.Line, f.EndLine)
	case f.Line > 0:
		return fmt.Sprintf("%s:%d", f.Path, f.Line)
	case f.Path != "":
		return f.Path
	}
	return "review"
}
