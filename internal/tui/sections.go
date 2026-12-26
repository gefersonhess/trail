package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// sectionHeader is a rule across w cells naming a section of a pane, with
// right set at its end: ── ⇄ PUBLIC API ──────── 3 changed ──.
func sectionHeader(s styles, icon, title, right string, w int) string {
	if s.page {
		return kindHead.row(s.accentBold.Render(title) + otherHalf + s.muted.Render(right))
	}
	head := "── " + icon + " " + strings.ToUpper(title) + " "
	tail := ""
	if right != "" {
		tail = " " + right + " ──"
	}
	fill := max(w-lipgloss.Width(head)-lipgloss.Width(tail), 2)
	return s.accentBold.Render(head) + s.border.Render(strings.Repeat("─", fill)) + s.muted.Render(tail)
}

// sectioned builds a pane's rows one section at a time and remembers the
// row each starts on, for } and { to jump between.
type sectioned struct {
	s      styles
	w      int
	rows   []string
	starts []int
}

func (b *sectioned) add(icon, title, right string, body []string) {
	if len(body) == 0 {
		return
	}
	if len(b.rows) > 0 {
		b.rows = append(b.rows, "")
	}
	b.starts = append(b.starts, len(b.rows))
	b.rows = append(b.rows, sectionHeader(b.s, icon, title, right, b.w))
	b.rows = append(b.rows, body...)
}

// railHeading marks a heading of the rail for a page, which draws it as one.
func (s styles) railHeading(line string) string {
	if s.page {
		return kindHead.row(line)
	}
	return line
}

// nextSection is the first start after top, or top when none is.
func nextSection(starts []int, top int) int {
	for _, at := range starts {
		if at > top {
			return at
		}
	}
	return top
}

// prevSection is the last start before top, or 0 when none is.
func prevSection(starts []int, top int) int {
	prev := 0
	for _, at := range starts {
		if at < top {
			prev = at
		}
	}
	return prev
}

func lastOf(starts []int) int {
	if len(starts) == 0 {
		return 0
	}
	return starts[len(starts)-1]
}

// groupStarts are the indices where a list's group changes, for } and { in
// a list pane.
func groupStarts(n int, groupOf func(i int) int) []int {
	starts := []int{}
	for i := range n {
		if i == 0 || groupOf(i) != groupOf(i-1) {
			starts = append(starts, i)
		}
	}
	return starts
}

// jumpGroup is the first item of the group after at's, or of the one before
// it; at when there is none.
func jumpGroup(starts []int, at int, forward bool) int {
	if forward {
		return nextSection(starts, at)
	}
	cur := 0
	for _, st := range starts {
		if st <= at {
			cur = st
		}
	}
	return prevSection(starts, cur)
}
