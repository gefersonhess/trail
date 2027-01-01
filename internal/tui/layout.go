package tui

import (
	"cmp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/config"
)

const (
	// narrowBelow is the width under which a screen shows one box at a time:
	// two boxes side by side would leave neither room for a line of code.
	narrowBelow = 80
	// A sidebar is about a quarter of the window, never narrower than a
	// section name and its count, never wider than a long owner/name with
	// its border and marker.
	sidebarMin = config.SidebarMin
	sidebarMax = 40
	// diffMin is the narrowest the review's diff gets beside a sidebar the
	// reviewer has widened.
	diffMin = 80
	// proseMax is the widest a paragraph wraps: past it, lines get too long
	// to read, however wide the window.
	proseMax = 100
)

func sidebarWidth(w int) int {
	return min(max(w*27/100, sidebarMin), sidebarMax)
}

// reviewSidebar is the review screen's sidebar in a window w wide: as
// review.sidebar_width sets it, < and > change it, never leaving the diff
// under 80 columns.
func (a *App) reviewSidebar(w int) int {
	side := a.opts.Config.Review.SidebarWidth
	if side == 0 {
		return sidebarWidth(w)
	}
	return clampSidebar(side, w)
}

func clampSidebar(side, w int) int {
	return max(min(side, w-diffMin-1), sidebarMin)
}

// resizeSidebar widens the review's sidebar by delta columns, or puts it
// back to fit the window when delta is 0, and saves the width.
func (a *App) resizeSidebar(delta int) tea.Cmd {
	cfg := a.opts.Config
	cfg.Review.SidebarWidth = 0
	if delta != 0 {
		cfg.Review.SidebarWidth = clampSidebar(a.reviewSidebar(a.width)+delta, a.width)
	}
	if cfg.Review.SidebarWidth == a.opts.Config.Review.SidebarWidth {
		return nil
	}
	return a.saveConfig(cfg)
}

const (
	// bandMin and bandMax are the rows of a path above or below the code,
	// with its border: a quarter of the window between them.
	bandMin = 7
	bandMax = 14
)

// pathAt is where the call path is in the layout on screen.
func (a *App) pathAt(side bool) config.Place {
	if side {
		return cmp.Or(a.opts.Config.Review.PathAtSideBySide, config.PlaceTop)
	}
	return cmp.Or(a.opts.Config.Review.PathAt, config.PlaceLeft)
}

// bandRows are the rows the call path takes above or below the code, 0 when
// it is beside it, hidden, or alone in a narrow window.
func (r *review) bandRows(a *App, height int) int {
	if r.wb.railHidden || a.width < narrowBelow || a.pathAt(r.pv.side) == config.PlaceLeft {
		return 0
	}
	return min(max(height/4, bandMin), bandMax)
}

// pathKeys are the keys that say where the call path goes.
var pathKeys = map[string]config.Place{"|h": config.PlaceLeft, "|k": config.PlaceTop, "|j": config.PlaceBottom}

// putPath moves the call path, for the layout on screen only, and keeps
// the choice.
func (r *review) putPath(a *App, at config.Place) tea.Cmd {
	var shown tea.Cmd
	if r.wb.railHidden {
		shown = r.toggleRail(a)
	}
	if at == a.pathAt(r.pv.side) {
		return shown
	}
	cfg := a.opts.Config
	if r.pv.side {
		cfg.Review.PathAtSideBySide = at
	} else {
		cfg.Review.PathAt = at
	}
	return tea.Batch(shown, a.saveConfig(cfg))
}

// split divides w into columns by weight, gap cells apart, so the columns
// and gaps fill w exactly: the last column takes what rounding leaves.
func split(w, gap int, weights ...int) []int {
	out := make([]int, len(weights))
	if len(weights) == 0 {
		return out
	}
	total := 0
	for _, wt := range weights {
		total += max(wt, 1)
	}
	room := max(w-gap*(len(weights)-1), len(weights))
	used := 0
	for i, wt := range weights[:len(weights)-1] {
		out[i] = max(room*max(wt, 1)/total, 1)
		used += out[i]
	}
	out[len(out)-1] = max(room-used, 1)
	return out
}

// columns sizes a table's columns to fit avail cells, gap cells apart: each
// as wide as its widest cell, and column flex taking what is left. When the
// cells don't fit, flex shrinks first, down to one cell, then the widest of
// the others.
func columns(rows [][]string, avail, flex, gap int) []int {
	n := 0
	for _, r := range rows {
		n = max(n, len(r))
	}
	widths := make([]int, n)
	for _, r := range rows {
		for i, c := range r {
			widths[i] = max(widths[i], lipgloss.Width(c))
		}
	}
	if n == 0 {
		return widths
	}
	room := avail - gap*(n-1)
	others := 0
	for i, wd := range widths {
		if i != flex {
			others += wd
		}
	}
	if flex >= 0 && flex < n {
		widths[flex] = max(room-others, 1)
	}
	for sum(widths) > room {
		widest := -1
		for i, wd := range widths {
			if wd > 1 && (widest < 0 || wd > widths[widest]) {
				widest = i
			}
		}
		if widest < 0 {
			break
		}
		widths[widest]--
	}
	return widths
}

func sum(ns []int) int {
	t := 0
	for _, n := range ns {
		t += n
	}
	return t
}

// cell pads or cuts text to w cells; right aligns it to the right.
func cell(text string, w int, right bool) string {
	text = ansi.Truncate(text, max(w, 0), "…")
	pad := max(w-lipgloss.Width(text), 0)
	if right {
		return spaces(pad) + text
	}
	return text + spaces(pad)
}

func spaces(n int) string {
	return strings.Repeat(" ", max(n, 0))
}

// clipLeft cuts plain text to w cells keeping its end, where an owner/name
// or a path says the most.
func clipLeft(text string, w int) string {
	if lipgloss.Width(text) <= w {
		return text
	}
	if w <= 0 {
		return ""
	}
	r := []rune(text)
	for len(r) > 0 && lipgloss.Width(string(r)) > w-1 {
		r = r[1:]
	}
	return "…" + string(r)
}
