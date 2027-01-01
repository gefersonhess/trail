package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
)

const maxBack = 200

// moves is where the reviewer has been in the code.
type moves struct {
	back, forward []spot
	// last is where they were when a key was last answered.
	last spot
	// jumping is true while a key that jumps within a function is answered.
	jumping bool
}

// jumps are the keys that leave a line to come back to, also when they stay
// in the function.
var jumps = map[string]bool{
	"gg": true, "G": true, "]c": true, "[c": true, "]h": true, "[h": true, "]t": true, "[t": true, "n": true, "N": true,
}

// arrived keeps the line the reviewer was on when they are in another function
// or file now, or jumped within one.
func (r *review) arrived(a *App, jumped bool) {
	if r.Opened == nil {
		return
	}
	now, was := r.spot(a), r.moves.last
	if !now.inDiff {
		return
	}
	if was.inDiff && (now.file != was.file || now.node != was.node || now.pathID != was.pathID || jumped && now.at != was.at) {
		r.moves.back = append(r.moves.back, was)
		r.moves.back = r.moves.back[max(0, len(r.moves.back)-maxBack):]
		r.moves.forward = nil
	}
	r.moves.last = now
}

// again goes to the last place in from, leaving this one in to.
func (r *review) again(a *App, from, to *[]spot, none string) tea.Cmd {
	if len(*from) == 0 {
		a.warn(none)
		return nil
	}
	p := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	*to = append(*to, r.moves.last)
	r.landOn = p.at
	cmd := r.goTo(a, p)
	r.landOn = landing{}
	r.moves.last = r.spot(a)
	return cmd
}

// here is what is on screen, as a stop.
func (r *review) here() reviewing.Stop {
	st := r.pv.current()
	here := reviewing.Stop{Path: r.pathIndex(), Row: st.row, File: st.file}
	if st.node != nil {
		here.Node = st.node.ID
	}
	return here
}

func (r *review) nextStop(a *App, n, dir int) tea.Cmd {
	stops := r.Stops()
	at := r.Beside(stops, r.here(), dir)
	if at < 0 {
		if dir < 0 {
			a.warn("this is the first change")
			return nil
		}
		left := 0
		for _, s := range stops {
			if !r.StopSeen(s) {
				left++
			}
		}
		if left == 0 {
			a.warn("that was the last change · you have seen everything")
		} else {
			a.warn(fmt.Sprintf("that was the last change · %d not seen, ]u goes to the next", left))
		}
		return nil
	}
	at = max(0, min(at+(n-1)*dir, len(stops)-1))
	return r.openStop(a, stops[at])
}

func (r *review) nextStopChange(a *App, dir int) tea.Cmd {
	stops := r.Stops()
	if at := r.Beside(stops, r.here(), dir); at >= 0 {
		r.landOn = landing{change: dir}
		return r.openStop(a, stops[at])
	}
	return r.nextStop(a, 1, dir)
}

// nextUnseen opens the next change not seen yet, from here on and then from
// the start.
func (r *review) nextUnseen(a *App) tea.Cmd {
	stops, here := r.Stops(), r.here()
	at := slices.IndexFunc(stops, func(s reviewing.Stop) bool {
		return s.Node == here.Node && (here.Node != "" || s.File == here.File)
	})
	for i := range stops {
		s := stops[(at+1+i)%len(stops)]
		if !r.StopSeen(s) && (s.Node != here.Node || s.File != here.File) {
			return r.openStop(a, s)
		}
	}
	a.warn("you have seen everything")
	return nil
}

func (r *review) openStop(a *App, s reviewing.Stop) tea.Cmd {
	how := r.how(s)
	from := r.pv.current().node
	if s.Node == "" {
		if how != "" && from != nil {
			a.done("next are the tests and files outside the paths")
		}
		return r.openFiles(a, string(s.Group), s.File)
	}
	if how == "another branch" {
		said := r.Short(s.Node) + " starts a path of its own"
		if above := r.treeWay(s.Path, s.Node); len(above) > 0 {
			said = "another branch: " + r.Short(above[0]) + " calls " + r.Short(s.Node)
		}
		a.done(said)
	}
	return r.openFunction(a, s.Path, s.Node, nil)
}

// how says how a stop hangs together with what is on screen.
func (r *review) how(s reviewing.Stop) string {
	here := r.here()
	calls := func(from, to string) bool {
		return slices.ContainsFunc(r.Callers(to), func(c reviewing.Site) bool { return c.Node == from })
	}
	switch {
	case s.Node == "":
		return "a file"
	case slices.Contains(r.ChangedTypes(r.PathList()[s.Path]), s.Node):
		return "a type"
	case here.Node == "":
		return ""
	case calls(here.Node, s.Node):
		return "called here"
	case calls(s.Node, here.Node), slices.Contains(r.treeWay(s.Path, s.Node), here.Node):
		return ""
	}
	return "another branch"
}

// treeWay is the functions the tree shows above a node of a path, its caller
// first.
func (r *review) treeWay(path int, id string) []string {
	rows := r.CallRows(r.PathList()[path])
	at := rowOf(rows, id)
	if at < 0 {
		return nil
	}
	var way []string
	depth := rows[at].Row.Depth
	for i := at - 1; i >= 0 && depth > 0; i-- {
		if rows[i].Row.Depth >= depth {
			continue
		}
		depth = rows[i].Row.Depth
		if rows[i].Kind != reviewing.GroupRow {
			way = append(way, rows[i].Row.Node)
			continue
		}
		// The functions of a folded group call what is under it.
		for _, caller := range slices.Backward(rows[i+1].Chain) {
			way = append(way, caller)
		}
	}
	return way
}

// rowOf is the row that shows a node in full, or else its first, or -1.
func rowOf(rows []reviewing.CallRow, id string) int {
	if at := slices.IndexFunc(rows, func(c reviewing.CallRow) bool {
		return c.Kind == reviewing.NodeRow && c.Row.Node == id && !c.Row.Join
	}); at >= 0 {
		return at
	}
	return slices.IndexFunc(rows, func(c reviewing.CallRow) bool {
		return c.Kind != reviewing.GroupRow && (c.Row.Node == id || slices.Contains(c.Chain, id))
	})
}

// openFunction opens a function of a path, reached by route, or by the way the
// tree shows when that is nil.
func (r *review) openFunction(a *App, path int, id string, route []string) tea.Cmd {
	paths := r.PathList()
	if path < 0 || path >= len(paths) {
		return nil
	}
	rows := r.CallRows(paths[path])
	at := rowOf(rows, id)
	if at < 0 {
		return nil
	}
	var cmd tea.Cmd
	if r.pv.pathID != paths[path].ID {
		cmd = r.showPath(a, path, rows[at].At)
	}
	step := slices.IndexFunc(r.pv.steps, func(s step) bool { return s.row == rows[at].At })
	if step < 0 {
		return cmd
	}
	// A folded row stands for a chain of functions, and shows the one asked for.
	if n := r.Nodes[id]; r.pv.steps[step].node.ID != id {
		r.pv.steps[step].node, r.pv.steps[step].file = &n, n.Path
	}
	cmd = tea.Batch(cmd, r.goStep(a, step))
	r.pv.route = route
	return cmd
}

// into enters the function of a call, and remembers the way there.
func (r *review) into(a *App, c call) tea.Cmd {
	from, to := r.pv.current().node, r.pv.steps[c.step].node
	route := append(slices.Clone(r.way()), to.ID)
	var others []string
	for _, site := range r.Callers(to.ID) {
		if site.Node != from.ID {
			others = append(others, r.Short(site.Node))
		}
	}
	if usual := r.treeWay(r.pathIndex(), to.ID); len(others) > 0 && len(usual) > 0 && usual[0] != from.ID {
		a.done(fmt.Sprintf("you came in from %s · also called by %s", from.Short, strings.Join(others, ", ")))
	}
	cmd := r.goStep(a, c.step)
	r.pv.route = route
	return cmd
}

// out goes to the line that calls the function on screen: the caller the
// reviewer came by first, then the others in the tree's order.
func (r *review) out(a *App, n int) tea.Cmd {
	node := r.pv.current().node
	if node == nil {
		a.warn("nothing calls a file")
		return nil
	}
	came, before := "", []string(nil)
	if way := r.way(); len(way) > 1 {
		before = slices.Clone(way[:len(way)-1])
		came = before[len(before)-1]
	}
	sites := r.Callers(node.ID)
	slices.SortStableFunc(sites, func(x, y reviewing.Site) int {
		switch came {
		case x.Node:
			return -1
		case y.Node:
			return 1
		}
		return 0
	})
	if n > len(sites) {
		if len(sites) == 0 {
			a.warn(node.Short + " is where this path starts")
		} else {
			a.warn("nothing else calls " + node.Short)
		}
		return nil
	}
	site := sites[n-1]
	path, route := site.Path, []string(nil)
	if site.Node == came {
		path, route = r.pathIndex(), before
	}
	r.landOn = landing{line: site.Lines[0], call: node.Short[strings.LastIndex(node.Short, ".")+1:]}
	for _, was := range slices.Backward(r.moves.back) {
		if was.node == site.Node && slices.Contains(site.Lines, was.at.line) {
			r.landOn = was.at
			break
		}
	}
	return r.openFunction(a, path, site.Node, route)
}

// number is the place of what is on screen among the changes, as 3/10.
func (r *review) number() string {
	stops, here := r.Stops(), r.here()
	for i, s := range stops {
		if s.Node == here.Node && (here.Node != "" || s.File == here.File) {
			return fmt.Sprintf("change %d/%d", i+1, len(stops))
		}
	}
	if st := r.pv.current().node; st != nil && st.Status == protocol.NodeContext {
		return "not changed"
	}
	return ""
}
