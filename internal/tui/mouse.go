package tui

import (
	tea "github.com/charmbracelet/bubbletea"
)

// wheelLines is how many code or conversation lines one mouse-wheel tick
// scrolls.
const wheelLines = 3

// rect is a 0-based terminal cell rectangle [x, x+w) x [y, y+h).
type rect struct {
	x, y, w, h int
}

func (r rect) contains(x, y int) bool {
	return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h
}

// paneHit records a pane's screen rectangle from the last frame.
type paneHit struct {
	rect   rect
	layout string
	pane   string
}

// tabHit records a screen tab's rectangle in the top bar (row 0).
type tabHit struct {
	rect   rect
	screen screen
}

// rowTarget maps one visible inner row of the diff box to its diffLine index
// and whether the row belongs to an inline box under that line.
type rowTarget struct {
	line   int
	inline bool
}

func (a *App) addHit(x, y, w, h int, layout, pane string) {
	if w <= 0 || h <= 0 {
		return
	}
	a.mouseHits = append(a.mouseHits, paneHit{
		rect:   rect{x: x, y: y, w: w, h: h},
		layout: layout,
		pane:   pane,
	})
}

func (a *App) hitAt(x, y int) (paneHit, bool) {
	for i := len(a.mouseHits) - 1; i >= 0; i-- {
		if a.mouseHits[i].rect.contains(x, y) {
			return a.mouseHits[i], true
		}
	}
	return paneHit{}, false
}

func (a *App) mouse(msg tea.MouseMsg) tea.Cmd {
	if msg.Action != tea.MouseActionPress {
		return nil
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		return a.wheel(msg, -1)
	case tea.MouseButtonWheelDown:
		return a.wheel(msg, 1)
	case tea.MouseButtonLeft:
		return a.click(msg)
	case tea.MouseButtonNone, tea.MouseButtonMiddle, tea.MouseButtonRight,
		tea.MouseButtonWheelLeft, tea.MouseButtonWheelRight,
		tea.MouseButtonBackward, tea.MouseButtonForward,
		tea.MouseButton10, tea.MouseButton11:
	}
	return nil
}

func (a *App) wheel(msg tea.MouseMsg, dir int) tea.Cmd {
	if a.help {
		return nil
	}
	key := "j"
	if dir < 0 {
		key = "k"
	}
	if a.typing() {
		if a.screen == screenReview && a.review != nil && a.review.popup != nil {
			return a.review.popupKey(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
		}
		return nil
	}
	if a.screen == screenReview && a.review != nil && a.review.opened != nil {
		r := a.review
		switch r.view {
		case viewPath:
			if h, ok := a.hitAt(msg.X, msg.Y); ok && h.layout == "path" && h.pane == "graph" {
				a.setFocus("path", r.pathPanes(a), "graph")
				cmd, _ := r.pathFocusKey(a, key)
				return cmd
			}
			return r.pathKey(a, key, wheelLines)
		case viewThreads:
			if a.width >= narrowBelow && msg.X >= a.width/2 {
				r.threads.top = max(r.threads.top+dir*wheelLines, 0)
				return nil
			}
			return r.threadsKey(a, key)
		case viewOverview, viewResume, viewSend, viewCommits, viewMap, viewUnset:
			a.focusHit(msg.X, msg.Y)
			cmd, _ := r.key(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
			return cmd
		}
	}
	if a.screen == screenInbox {
		a.focusHit(msg.X, msg.Y)
		cmd, _ := a.inboxKey(key)
		return cmd
	}
	if a.screen == screenSettings {
		a.focusHit(msg.X, msg.Y)
		cmd, _ := a.settingsKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
		return cmd
	}
	return nil
}

func (a *App) click(msg tea.MouseMsg) tea.Cmd {
	if a.help || a.typing() {
		return nil
	}
	a.keys.reset()
	a.gHeld = false
	if msg.Y == 0 {
		for _, t := range a.tabHits {
			if t.rect.contains(msg.X, msg.Y) {
				a.switchScreen(t.screen)
				return a.entered()
			}
		}
		return nil
	}
	h, ok := a.hitAt(msg.X, msg.Y)
	if !ok {
		return nil
	}
	layoutName, panes := a.layout()
	if layoutName == "" || layoutName != h.layout {
		return nil
	}
	prevFocus, _ := a.focusOf(layoutName, panes)
	if h.layout == "path" && a.review != nil {
		return a.clickPath(msg, h, panes, prevFocus.name)
	}
	a.setFocus(layoutName, panes, h.pane)
	return nil
}

func (a *App) clickPath(msg tea.MouseMsg, h paneHit, panes []pane, prevFocus string) tea.Cmd {
	r := a.review
	pv := &r.pv
	switch h.pane {
	case "diff":
		a.setFocus("path", panes, "diff")
		row := msg.Y - (h.rect.y + 1)
		if row < 0 || row >= len(pv.rowTargets) {
			return nil
		}
		rt := pv.rowTargets[row]
		dl := r.lines(a)
		if rt.line < 0 || rt.line >= len(dl) {
			return nil
		}
		pv.cursor = rt.line
		pv.clamp(a)
		if rt.inline {
			panes = r.pathPanes(a)
			a.setFocus("path", panes, "this line")
		}
		return r.markSeen(a)
	case "graph":
		a.setFocus("path", panes, "graph")
		row := msg.Y - (h.rect.y + 1)
		if row < 0 || row >= len(pv.graphPick) {
			return nil
		}
		pick := pv.graphPick[row]
		if pick < 0 {
			return nil
		}
		if prevFocus == "graph" && pv.graphAt == pick {
			cmd, _ := r.pathFocusKey(a, "enter")
			return cmd
		}
		pv.graphAt = pick
		return nil
	default:
		a.setFocus("path", panes, h.pane)
		return nil
	}
}

func (a *App) focusHit(x, y int) {
	h, ok := a.hitAt(x, y)
	if !ok {
		return
	}
	layoutName, panes := a.layout()
	if layoutName != "" && layoutName == h.layout {
		a.setFocus(layoutName, panes, h.pane)
	}
}
