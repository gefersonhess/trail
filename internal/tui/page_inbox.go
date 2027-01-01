package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

// detailShare is the part of a page's list the details under it take, and
// detailMin the fewest rows they get.
const (
	detailShare = 4
	detailMin   = 9
)

// shortSections are the sections' names where they stand beside a number.
var shortSections = map[store.Section]string{
	store.SectionWaiting: "waiting", store.SectionRequested: "requested", store.SectionYours: "yours",
	store.SectionWatching: "watching", store.SectionDone: "done",
}

// inboxPage draws the inbox for a page: the sections, the repositories, every
// open section in one list, and the pull request under the cursor below it.
func (a *App) inboxPage(height int) {
	s := a.styles
	in := &a.inbox
	counts := map[store.Section]int{}
	all := 0
	for _, p := range in.pulls {
		if a.inRepo(p) {
			sec := reviewing.SectionOf(p)
			counts[sec]++
			if sec != store.SectionDone {
				all++
			}
		}
	}
	sideW := min(sidebarWidth(a.width), 30)
	mainW := max(a.width-sideW-1, 8)

	sections := []string{}
	add := func(on bool, name string, n int) {
		i := len(sections)
		style := s.body
		if on {
			style = s.activeRow
		}
		sections = append(sections, style.Render(sideRow(false, strconv.Itoa(i)+" ", name, strconv.Itoa(n), sideW-4)))
		a.mark(target{pane: "inbox", row: i}, sections[i:])
	}
	add(in.all, "all", all)
	for i, sec := range store.Sections {
		add(!in.all && i == in.section, shortSections[sec], counts[sec])
	}
	a.render(box{title: "inbox", tone: toneContext, rows: sections, keys: inboxPanes[1].keys}, sideW, a.state("inbox", inboxPanes, "inbox"))
	a.render(box{title: "repositories", tone: toneContext, rows: a.repoRows(sideW - 4), keys: inboxPanes[2].keys},
		sideW, a.state("inbox", inboxPanes, "repositories"))

	pulls := a.sectionPulls()
	details := max(height/detailShare, detailMin)
	room := max(height-details-2, 3)
	rows, cursorRow := a.inboxList(pulls, counts, mainW-4)
	layout := a.layoutRows(pulls)
	var header []string
	if len(pulls) > 0 {
		header = []string{a.pullHeader(layout, mainW-4)}
	}
	rows = append(header, a.scrollList("pull requests", rows, cursorRow, room-len(header))...)
	for len(rows) < room {
		rows = append(rows, "")
	}
	tag := a.repoName()
	if in.filter != "" {
		tag = "filtered: " + in.filter + " · " + tag
	}
	name := "all"
	if !in.all {
		name = sectionNames[store.Sections[in.section]]
	}
	a.render(box{title: name, tag: tag, tone: toneStructure, rows: rows, keys: inboxPanes[0].keys},
		mainW, a.state("inbox", inboxPanes, "pull requests"))
	under := box{tone: toneNeutral}
	if in.cursor < len(pulls) {
		under = a.inboxDetails(pulls[in.cursor], mainW, details)
	}
	a.render(under, mainW, boxPlain)
}

// inboxList are the pull requests' rows under their sections, and the row the
// cursor is on.
func (a *App) inboxList(pulls []store.Pull, counts map[store.Section]int, w int) ([]string, int) {
	s := a.styles
	in := &a.inbox
	var rows []string
	switch {
	case in.err != nil:
		rows = append(rows, s.failed(errorText(in.err)))
	case !in.loaded:
		rows = append(rows, s.muted.Render("reading the store"))
	case len(in.pulls) == 0:
		rows = append(rows, s.muted.Render("Nothing yet. Add the repositories you review in settings."))
	case len(pulls) == 0:
		rows = append(rows, s.muted.Render("nothing here"))
	}
	layout := a.layoutRows(pulls)
	cursorRow := 0
	var last store.Section
	for i, p := range pulls {
		if sec := reviewing.SectionOf(p); in.all && (i == 0 || sec != last) {
			last = sec
			if i > 0 {
				rows = append(rows, "")
			}
			rows = append(rows, sectionHeader(s, "", fmt.Sprintf("%d %s", slices.Index(store.Sections, sec)+1, shortSections[sec]), strconv.Itoa(counts[sec]), w))
		}
		if i == in.cursor {
			cursorRow = len(rows)
		}
		rows = append(rows, a.pullLine(p, i == in.cursor, layout, w))
		a.mark(target{pane: "pull requests", row: i}, rows[len(rows)-1:])
	}
	if n := counts[store.SectionDone]; in.all && n > 0 {
		rows = append(rows, "", s.muted.Render(fmt.Sprintf("5 done: %d, folded", n)))
	}
	return rows, cursorRow
}

// lastPoll says when trail watch last asked the hosts.
func (a *App) lastPoll() string {
	var last time.Time
	for _, p := range a.inbox.polls {
		if p.At.After(last) {
			last = p.At
		}
	}
	if last.IsZero() {
		return "not checked yet"
	}
	return "checked " + ago(last) + " ago"
}

// pickSection shows section i of a page's sidebar: 0 is all of them.
func (in *inbox) pickSection(i int) {
	in.all, in.cursor = i == 0, 0
	if i > 0 {
		in.section = min(i, len(store.Sections)) - 1
	}
}

func (in *inbox) stepSection(by int) {
	n := len(store.Sections) + 1
	at := 0
	if !in.all {
		at = in.section + 1
	}
	in.pickSection((at + by + n) % n)
}

// inboxDetails is a page's box under the list: what happened to the pull
// request under the cursor, and its description.
func (a *App) inboxDetails(p store.Pull, w, room int) box {
	s := a.styles
	inner := max(w-4, 16)
	meta := []string{p.Repo, p.Author}
	if p.Checks != "" {
		meta = append(meta, "checks "+strings.ToLower(p.Checks))
	}
	if p.Draft {
		meta = append(meta, "draft")
	}
	b := sectioned{s: s, w: inner}
	var what []string
	if p.Reason != "" {
		what = append(what, wrapIn(s.body, p.Reason, min(inner, proseMax))...)
	}
	for _, c := range p.Failing {
		what = append(what, s.danger.Render("✗ ")+s.body.Render(c.Name))
	}
	for _, t := range p.Threads {
		if t.Answered && !t.Resolved {
			what = append(what, s.warn.Render("● ")+s.body.Render(t.LastBy)+s.muted.Render(fmt.Sprintf(" answered on %s:%d", t.Path, t.Line)))
		}
	}
	for _, c := range p.Since {
		what = append(what, s.muted.Render(short(c.SHA)+" ")+s.body.Render(clip(c.Subject, inner-shortCommit-1)))
	}
	b.add("", "what happened", ago(p.UpdatedAt), what)
	if body := strings.TrimSpace(p.Body); body != "" {
		b.add("", "description", "", s.markdown(body, inner))
	}
	if len(b.rows) > room {
		b.rows = b.rows[:room]
	}
	return box{title: fmt.Sprintf("#%d %s", p.Number, p.Title), tag: strings.Join(meta, " · "), tone: toneNeutral, rows: b.rows}
}
