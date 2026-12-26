package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/protocol"
)

// canvasKey is gp: the agent of the chat draws the path in focus on a canvas
// of its session, with the canvas tools it has there.
func (r *review) canvasKey(a *App) tea.Cmd {
	p, ok := r.pathInFocus(a)
	if !ok {
		a.warn("gp needs a path: pick one")
		return nil
	}
	cmd := r.openDiscuss(a, askContext{label: "path · " + r.pathName(p), extra: r.pathGraph(p)})
	if r.popup != nil && r.popup.kind == popupDiscuss {
		r.popup.title = "draw this path"
		r.popup.text = newTextLine("Draw this path on a canvas: one box per function, one arrow per call, and mark what changed.")
	}
	return cmd
}

func (r *review) pathInFocus(a *App) (protocol.Path, bool) {
	paths := r.pathList()
	if r.diffFocused(a) {
		for _, p := range paths {
			if p.ID == r.pv.pathID {
				return p, true
			}
		}
		return protocol.Path{}, false
	}
	cur := r.currentRailItem()
	if cur.kind != railPath && cur.kind != railStep || cur.path >= len(paths) {
		return protocol.Path{}, false
	}
	return paths[cur.path], true
}

// pathGraph is p's functions and the calls between them as text.
func (r *review) pathGraph(p protocol.Path) string {
	var b strings.Builder
	number := map[string]int{}
	b.WriteString("Functions:\n")
	for _, row := range p.Rows {
		n := r.nodes[row.Node]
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
