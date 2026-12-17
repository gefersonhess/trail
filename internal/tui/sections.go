package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// sectionHeader is a rule across w cells naming a section of a pane, with
// right set at its end: ── ⇄ PUBLIC API ──────── 3 changed ──.
func sectionHeader(s styles, icon, title, right string, w int) string {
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
	for i := len(starts) - 1; i >= 0; i-- {
		if starts[i] < top {
			return starts[i]
		}
	}
	return 0
}

func lastOf(starts []int) int {
	if len(starts) == 0 {
		return 0
	}
	return starts[len(starts)-1]
}
