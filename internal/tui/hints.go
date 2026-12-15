package tui

import (
	"fmt"
	"path"
	"strings"
)

// A hint is where a jump key lands: a line of the step's lines, or another
// step.
type hint struct {
	key string
	// line is the line's index in the step's lines, or -1 for a step.
	line int
	step int
	// call names the function ]] goes into from the cursor's line.
	call string
}

func (a *App) jumpHints() bool {
	f := a.opts.Config.Review.JumpHints
	return f == nil || *f
}

// hints are where ]c [c ]s [s ]] [[ go from the cursor, worked out by the
// same functions the keys run.
func (r *review) hints(a *App, lines []diffLine) []hint {
	pv := &r.pv
	if !a.jumpHints() || len(lines) == 0 {
		return nil
	}
	var out []hint
	for _, c := range []struct {
		key string
		dir int
	}{{"]c", 1}, {"[c", -1}} {
		if i, ok := nextChange(lines, pv.cursor, c.dir); ok {
			out = append(out, hint{key: c.key, line: i})
		} else if s := pv.at + c.dir; s >= 0 && s < len(pv.steps) {
			out = append(out, hint{key: c.key, line: -1, step: s})
		}
	}
	if pv.at+1 < len(pv.steps) {
		out = append(out, hint{key: "]s", line: -1, step: pv.at + 1})
	}
	if pv.at > 0 {
		out = append(out, hint{key: "[s", line: -1, step: pv.at - 1})
	}
	for k, s := range r.calls(lines) {
		key := "]]"
		if k > 0 {
			key = fmt.Sprintf("%d]]", k+1)
		}
		out = append(out, hint{key: key, line: pv.cursor, call: r.stepName(s)})
	}
	if n := len(pv.back); n > 0 {
		j := pv.back[n-1]
		if j.step == pv.at {
			out = append(out, hint{key: "[[", line: j.cursor})
		} else {
			out = append(out, hint{key: "[[", line: -1, step: j.step})
		}
	}
	return out
}

// stepName is what a hint calls a step: its function, and its file when
// that isn't the current step's.
func (r *review) stepName(i int) string {
	pv := &r.pv
	s := pv.steps[i]
	name := path.Base(s.file)
	if s.node != nil {
		name = s.node.Short
		if s.file != pv.current().file {
			name += " · " + path.Base(s.file)
		}
	}
	return name
}

// hintChips draws the hints on the lines first to last the view shows:
// each on its line, one out of view on the first or last line with an arrow
// and how far it is, another step on the first or last line by its name.
// Hints landing in the same place share a chip.
func (r *review) hintChips(a *App, lines []diffLine, first, last int) map[int]string {
	hs := r.hints(a, lines)
	if len(hs) == 0 {
		return nil
	}
	pv := &r.pv
	number := func(i int) int {
		if l := lines[max(0, min(i, len(lines)-1))]; l.new != 0 {
			return l.new
		}
		return lines[max(0, min(i, len(lines)-1))].old
	}
	type place struct {
		row          int
		arrow, after string
	}
	var order []place
	keys := map[place][]string{}
	for _, h := range hs {
		p := place{row: h.line, arrow: "◂"}
		switch {
		case h.line < 0 && h.step > pv.at:
			p = place{row: last, arrow: "↓", after: " " + r.stepName(h.step)}
		case h.line < 0:
			p = place{row: first, arrow: "↑", after: " " + r.stepName(h.step)}
		case h.line < first:
			p = place{row: first, arrow: "↑", after: fmt.Sprintf(" -%d", number(pv.cursor)-number(h.line))}
		case h.line > last:
			p = place{row: last, arrow: "↓", after: fmt.Sprintf(" +%d", number(h.line)-number(pv.cursor))}
		case h.call != "":
			p.after = " " + h.call
		}
		if _, ok := keys[p]; !ok {
			order = append(order, p)
		}
		keys[p] = append(keys[p], h.key)
	}
	style := a.styles.body.Background(a.styles.p.WarnSoft).Foreground(a.styles.p.Warn)
	out := map[int]string{}
	for _, p := range order {
		chip := style.Render(" " + p.arrow + " " + strings.Join(keys[p], " ") + p.after + " ")
		if out[p.row] != "" {
			chip = out[p.row] + a.styles.body.Render(" ") + chip
		}
		out[p.row] = chip
	}
	return out
}
