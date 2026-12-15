package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

func (a *App) jumpHints() bool {
	f := a.opts.Config.Review.JumpHints
	return f == nil || *f
}

// enterChips are the functions the keys enter from the step's lines: on the
// cursor's line ]] for its first call into the path, 2]] for its second and
// so on; and ]s on the line calling the next step, which then shows no ]].
// It reports whether ]s found its line.
func (r *review) enterChips(a *App, lines []diffLine) (map[int]string, bool) {
	pv := &r.pv
	if !a.jumpHints() || len(lines) == 0 {
		return nil, false
	}
	var keys = map[int][]string{}
	next, placed := pv.at+1, false
	if next < len(pv.steps) {
		for i, l := range lines {
			if !l.dim && slicesHasStep(r.calls(l), next) {
				keys[i] = append(keys[i], "]s "+r.stepName(next))
				placed = true
				break
			}
		}
	}
	if pv.cursor < len(lines) && len(keys[pv.cursor]) == 0 {
		for k, c := range r.calls(lines[pv.cursor]) {
			key := "]]"
			if k > 0 {
				key = fmt.Sprintf("%d]]", k+1)
			}
			keys[pv.cursor] = append(keys[pv.cursor], key+" "+c.name)
		}
	}
	style := a.styles.body.Background(a.styles.p.WarnSoft).Foreground(a.styles.p.Warn)
	out := map[int]string{}
	for i, ks := range keys {
		out[i] = style.Render(" " + strings.Join(ks, "  ") + " ")
	}
	return out, placed
}

func slicesHasStep(cs []call, step int) bool {
	for _, c := range cs {
		if c.step == step {
			return true
		}
	}
	return false
}

// nextStepTag names the next step in the diff box's title when no line of
// this one calls it.
func (r *review) nextStepTag(a *App) string {
	pv := &r.pv
	if !a.jumpHints() || pv.at+1 >= len(pv.steps) {
		return ""
	}
	if _, placed := r.enterChips(a, r.lines(a)); placed {
		return ""
	}
	return "]s → " + r.stepName(pv.at+1)
}

// stepName is what a hint calls a step: its function, and its file when
// that isn't the current step's.
func (r *review) stepName(i int) string {
	pv := &r.pv
	s := pv.steps[i]
	if s.node == nil {
		return s.file
	}
	if s.file != pv.current().file {
		return s.node.Short + " · " + s.file
	}
	return s.node.Short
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
func underline(text string, under [][2]int, style lipgloss.Style) string {
	var b strings.Builder
	pos := 0
	for _, u := range under {
		start, end := max(u[0], pos), min(u[1], len(text))
		if start >= end {
			continue
		}
		b.WriteString(style.Render(expand(text[pos:start])))
		b.WriteString(style.Underline(true).Render(expand(text[start:end])))
		pos = end
	}
	b.WriteString(style.Render(expand(text[pos:])))
	return b.String()
}
