package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gefersonhess/trail/internal/reviewing"
)

func (a *App) jumpHints() bool {
	f := a.opts.Config.Review.JumpHints
	return f == nil || *f
}

// enterChips are the functions the keys enter from the step's lines: on the
// cursor's line ]] for its first call into the path, 2]] for its second and
// so on; and ]s for the call to the next change, on any line.
func (r *review) enterChips(a *App, lines []diffLine) map[int]string {
	pv := &r.pv
	if !a.jumpHints() || len(lines) == 0 {
		return nil
	}
	next := ""
	stops := r.Stops()
	if at := r.Beside(stops, r.here(), 1); at >= 0 {
		next = stops[at].Node
	}
	toNext := func(c call) bool { return next != "" && pv.steps[c.step].node.ID == next }
	keys := map[int][]string{}
	if at := slices.IndexFunc(lines, func(l diffLine) bool { return !l.dim && slices.ContainsFunc(r.calls(l), toNext) }); at >= 0 {
		keys[at] = []string{"]s " + r.Short(next)}
	}
	if pv.cursor < len(lines) {
		hinted := len(keys[pv.cursor]) > 0
		keys[pv.cursor] = nil
		for k, c := range r.calls(lines[pv.cursor]) {
			key := "]]"
			switch {
			case hinted && toNext(c):
				key = "]s"
			case k > 0:
				key = fmt.Sprintf("%d]]", k+1)
			}
			keys[pv.cursor] = append(keys[pv.cursor], key+" "+c.name)
		}
	}
	out := map[int]string{}
	for i, ks := range keys {
		if len(ks) == 0 {
			continue
		}
		out[i] = a.styles.chipAnsi.render(" " + strings.Join(ks, "  ") + " ")
	}
	return out
}

// stopsTag names the previous and the next change in the diff box's title, and
// how the next one hangs together with this.
func (r *review) stopsTag(a *App) string {
	if !a.jumpHints() {
		return ""
	}
	stops, here := r.Stops(), r.here()
	var out []string
	if at := r.Beside(stops, here, 1); at >= 0 {
		next := "]s → " + r.stopName(stops[at])
		if how := r.how(stops[at]); how != "" {
			next += ", " + how
		}
		out = append(out, next)
	}
	if at := r.Beside(stops, here, -1); at >= 0 {
		out = append(out, "[s ← "+r.stopName(stops[at]))
	}
	return strings.Join(out, " · ")
}

// stopName is what a hint calls a change: its function, and its file when that
// isn't the one on screen.
func (r *review) stopName(s reviewing.Stop) string {
	if s.Node == "" {
		return s.File
	}
	if s.File != r.pv.current().file {
		return r.Short(s.Node) + " · " + s.File
	}
	return r.Short(s.Node)
}

// underlines are the byte ranges of l's text naming a function ]] enters.
func (r *review) underlines(a *App, l diffLine) [][2]int {
	if !a.jumpHints() || l.dim {
		return nil
	}
	var out [][2]int
	for _, c := range r.calls(l) {
		if c.at >= 0 {
			short := c.name[strings.LastIndex(c.name, ".")+1:]
			out = append(out, [2]int{c.at, c.at + len(short)})
		}
	}
	return out
}

// underline draws text in style with the ranges in under underlined, tabs
// expanded.
func underline(text string, under [][2]int, style, underStyle ansiStyle) string {
	if len(under) == 0 {
		return style.render(expand(text))
	}
	var b strings.Builder
	pos := 0
	for _, u := range under {
		start, end := max(u[0], pos), min(u[1], len(text))
		if start >= end {
			continue
		}
		b.WriteString(style.render(expand(text[pos:start])))
		b.WriteString(underStyle.render(expand(text[start:end])))
		pos = end
	}
	b.WriteString(style.render(expand(text[pos:])))
	return b.String()
}
