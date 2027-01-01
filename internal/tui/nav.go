package tui

import (
	"slices"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/store"
)

// isBack reports whether key goes back one level.
func isBack(key string) bool {
	return slices.Contains(backKeys, key)
}

// back answers esc, - and q on every screen: it leaves one level of the
// screen, then goes back to the screen this one was opened from, and q at
// the very top quits.
func (a *App) back(key string) tea.Cmd {
	var cmd tea.Cmd
	left := false
	switch a.screen {
	case screenInbox:
		left = a.inboxBack()
	case screenReview:
		if a.review != nil {
			cmd, left = a.review.back(a, key)
		}
	case screenSettings:
		left = a.settingsBack()
	case screenUnset:
	}
	if left {
		return cmd
	}
	if n := len(a.history); n > 0 {
		prev := a.history[n-1]
		a.history = a.history[:n-1]
		a.entering = prev != a.screen
		a.screen = prev
		return a.entered()
	}
	if key == "q" {
		return a.quit(key)
	}
	return nil
}

// remember records the screen being left for back, keeping each screen once
// so going back never loops.
func (a *App) remember(left, next screen) {
	a.history = slices.DeleteFunc(a.history, func(s screen) bool { return s == left || s == next })
	a.history = append(a.history, left)
}

// inboxBack clears the filter, then the repository, then gives the pull
// requests the focus; it reports whether there was one of them to undo.
func (a *App) inboxBack() bool {
	in := &a.inbox
	switch {
	case a.opts.Store == nil:
		return false
	case in.filter != "":
		in.filter = ""
	case in.repo != repoChoice{}:
		in.repo = repoChoice{}
		in.cursor = 0
	default:
		if f, _ := a.focusOf("inbox", inboxPanes); f.name == "pull requests" {
			return false
		}
		a.setFocus("inbox", inboxPanes, "pull requests")
	}
	return true
}

// settingsBack gives the categories the focus.
func (a *App) settingsBack() bool {
	if f, _ := a.focusOf("settings", settingsPanes); f.name == "categories" {
		return false
	}
	a.setFocus("settings", settingsPanes, "categories")
	return true
}

// back leaves the review one level: in the diff, esc first cancels a
// selection and leaves this line; then the right pane gives the rail the
// focus.
func (r *review) back(a *App, key string) (tea.Cmd, bool) {
	if r.target.Discussion != nil {
		return nil, key == "esc" && r.discussionBack()
	}
	if r.Opened == nil {
		return nil, false
	}
	panes := r.workbenchPanes(a)
	focus, _ := a.focusOf("workbench", panes)
	if focus.name == "review" {
		return nil, false
	}
	if key == "esc" && focus.name == "threads" && r.leaveTalk() {
		return nil, true
	}
	if key == "esc" && focus.name == "commits" && r.cl.marking {
		r.cl.marking = false
		return nil, true
	}
	if focus.name == "send" && (r.send.marking || r.send.asking != nil) {
		r.send.marking, r.send.asking = false, nil
		return nil, true
	}
	if key == "esc" && r.diffFocused(a) {
		if r.pv.visual >= 0 {
			r.pv.visual = -1
			return nil, true
		}
		if focus.name == "this line" {
			a.setFocus("workbench", panes, "diff")
			return nil, true
		}
	}
	if from := r.wb.from; from != railUnset {
		r.wb.from = railUnset
		return r.openPane(a, from), true
	}
	r.focusRail(a)
	return nil, true
}

// crumbs say where the reviewer is inside the screen, for the header.
func (a *App) crumbs() []string {
	switch a.screen {
	case screenReview:
		if a.review == nil {
			return nil
		}
		return a.review.crumbs(a)
	case screenSettings:
		return a.settingsCrumbs()
	case screenInbox, screenUnset:
	}
	if a.opts.Store == nil {
		return nil
	}
	in := a.inbox
	out := []string{sectionNames[store.Sections[in.section]]}
	if in.all {
		out = []string{}
	}
	if in.repo != (repoChoice{}) {
		out = append(out, a.repoName())
	}
	if in.filter != "" {
		out = append(out, "/"+in.filter)
	}
	return out
}

func (a *App) settingsCrumbs() []string {
	cfg := a.opts.Config
	cat := a.currentCategory()
	out := []string{cat.name(cfg)}
	if f, _ := a.focusOf("settings", settingsPanes); f.name != "settings" {
		return out
	}
	rows := a.settingRows()
	if at := a.rowCursor(); at < len(rows) && rows[at].kind == rowRepo {
		row := rows[at]
		if row.host < len(cfg.Hosts) && row.repo < len(cfg.Hosts[row.host].Repos) {
			out = append(out, cfg.Hosts[row.host].Repos[row.repo].Name)
		}
	}
	return out
}

func (r *review) crumbs(a *App) []string {
	if r.target.Discussion != nil {
		return r.discussionCrumbs()
	}
	label := r.label()
	if r.reopened != "" {
		label += " · " + r.reopened
	}
	out := []string{label}
	if r.Opened == nil {
		return out
	}
	if r.diffFocused(a) {
		pv := &r.pv
		out = append(out, pv.current().file)
		if at := r.number(); at != "" {
			out = append(out, at)
		}
		if f, _ := a.focusOf("workbench", r.workbenchPanes(a)); f.name == "this line" {
			out = append(out, "this line")
		}
		return out
	}
	cur := r.currentRailItem()
	switch cur.kind {
	case railOverview:
		return append(out, "overview")
	case railThread, railSince, railFinding:
		return append(out, "needs you")
	case railPath, railStep:
		if paths := r.PathList(); cur.path < len(paths) {
			return append(out, "paths", r.PathName(paths[cur.path]))
		}
		return append(out, "paths")
	case railThreads, railCommits, railSend, railAI:
		name, _ := r.paneRow(cur.kind)
		return append(out, "review", name)
	case railFiles, railFile:
		out = append(out, cur.group)
		if cur.file != "" {
			out = append(out, cur.file)
		}
		return out
	case railUnset:
	}
	return out
}
