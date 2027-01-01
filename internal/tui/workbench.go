package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

type railKind int

const (
	railUnset railKind = iota
	railOverview
	railThread
	railSince
	railFinding
	railPath
	railStep
	railFiles
	railFile
	// railThreads, railCommits and railSend are the review group: the pull
	// request's threads, the branch's commits and the review to send, each
	// a pane on the right.
	railThreads
	railCommits
	railSend
	// railAI is the review group's ai row, which opens the ai pane.
	railAI
)

type railItem struct {
	kind      railKind
	threadID  string
	storedThr *store.Thread
	findingID string
	path      int
	// row is the p.Rows index for a normal/chain step, or -1 for a group header.
	row int
	// targetRow is the target node's p.Rows index for a group header, or -1.
	targetRow int
	// stepAt is the index in the path's trimmed visible callRows.
	stepAt int
	group  string
	file   string
}

type workbench struct {
	cursor   int
	unfolded map[string]bool
	// allOpen unfolds what the reviewer hasn't folded: a page has the room.
	allOpen    bool
	previewTop int
	railHidden bool
	// otherHidden is railHidden of the layout that is not on screen.
	otherHidden bool
	inDiff      bool
	diffExact   bool
	// sections are the rows the right pane's sections start on, for } and {.
	sections []int
	// from is the pane of the review group the diff was opened from, which
	// leaving the diff returns to.
	from railKind
}

func (r *review) workbenchPanes(a *App) []pane {
	rail := pane{name: "review", row: 0, col: 0, keys: r.railPaneKeys()}
	row, col := 0, 1
	switch a.pathAt(r.pv.side) {
	case config.PlaceTop:
		row, col = 1, 0
	case config.PlaceBottom:
		rail.row, col = 2, 0
	case config.PlaceLeft:
	}
	var panes []pane
	if !r.wb.railHidden {
		panes = append(panes, rail)
	}
	panes = append(panes, pane{name: r.rightName(), row: row, col: col, keys: r.rightPaneKeys()})
	if r.showsDiff() {
		if keys := r.lineKeys(a); len(keys) > 0 {
			panes = append(panes, pane{name: "this line", row: row + 1, col: col, keys: keys})
		}
	}
	return panes
}

// rightName is the right pane's name: the list pane the rail's review group
// opens, or the diff and the previews.
func (r *review) rightName() string {
	if !r.showsDiff() {
		switch r.currentRailItem().kind {
		case railThreads:
			return "threads"
		case railCommits:
			return "commits"
		case railSend:
			return "send"
		case railAI:
			return "ai"
		case railOverview, railThread, railSince, railFinding, railPath, railStep, railFiles, railFile, railUnset:
		}
	}
	return "diff"
}

// listPane is the list pane that has the focus, or "" when none has.
func (r *review) listPane(a *App) string {
	focus, _ := a.focusOf("workbench", r.workbenchPanes(a))
	switch focus.name {
	case "threads", "commits", "send", "ai":
		return focus.name
	}
	return ""
}

func (r *review) diffFocused(a *App) bool {
	if !r.showsDiff() {
		return false
	}
	focus, _ := a.focusOf("workbench", r.workbenchPanes(a))
	return focus.name == "diff" || focus.name == "this line"
}

func (r *review) showsDiff() bool {
	if r.wb.inDiff && len(r.pv.steps) > 0 {
		return true
	}
	cur := r.currentRailItem()
	switch cur.kind {
	case railPath, railStep:
		return len(r.pv.steps) > 0
	case railFile:
		return cur.group != "hidden" && len(r.pv.steps) > 0
	case railFiles:
		return cur.group != "hidden" && len(r.pv.steps) > 0
	case railThreads, railCommits, railSend, railAI:
		return false
	case railOverview, railThread, railSince, railFinding, railUnset:
	}
	return r.wb.railHidden && len(r.pv.steps) > 0
}

func (r *review) railPaneKeys() [][2]string {
	cur := r.currentRailItem()
	switch cur.kind {
	case railOverview:
		if r.hasSince() {
			return [][2]string{{"⏎", "open"}, {"gs", "since"}, {"a", "ai"}}
		}
		return [][2]string{{"⏎", "open"}, {"a", "ai"}, {"N", "note"}}
	case railThread:
		return [][2]string{{"r", "reply"}, {"x", "resolve"}}
	case railSince:
		return [][2]string{{"⏎", "review"}, {"C", "commits"}}
	case railFinding:
		return [][2]string{{"y", "draft"}, {"n", "dismiss"}, {"u", "undo"}}
	case railPath, railStep:
		return [][2]string{{"⏎", "diff"}, {"za", "fold"}, {"mr", "seen"}}
	case railFiles, railFile:
		return [][2]string{{"⏎", "open"}, {"za", "fold"}}
	case railThreads, railCommits, railSend, railAI, railUnset:
	}
	return [][2]string{{"⏎", "open"}}
}

func (r *review) rightPaneKeys() [][2]string {
	if r.showsDiff() {
		st := r.pv.current()
		switch {
		case st.node == nil && isMarkdown(st.file) && r.pv.mdShown:
			return [][2]string{{"]c", "change"}, {"cc", "comment"}, {"p", "source"}, {"esc", "rail"}}
		case st.node == nil && isMarkdown(st.file):
			return [][2]string{{"]c", "change"}, {"cc", "comment"}, {"p", "rendered"}, {"esc", "rail"}}
		}
		return [][2]string{{"]c", "change"}, {"]]", "follow"}, {"cc", "comment"}, {"t", "split"}, {"esc", "rail"}}
	}
	cur := r.currentRailItem()
	switch cur.kind {
	case railThread:
		return [][2]string{{"r", "reply"}, {"x", "resolve"}, {"ctrl+d/u", "scroll"}}
	case railFinding:
		return [][2]string{{"y", "draft"}, {"n", "dismiss"}, {"i", "ask ai"}, {"ctrl+d/u", "scroll"}}
	case railSince:
		return [][2]string{{"⏎", "review changes since"}, {"ctrl+d/u", "scroll"}}
	case railThreads:
		return r.threadsBoxKeys()
	case railCommits:
		return [][2]string{{"⏎", "review it"}, {"V", "range"}, {"a", "all"}, {"esc", "rail"}}
	case railAI:
		if fs := r.paneFindings(); r.aiPane.at < len(fs) && fs[r.aiPane.at].Suggested {
			return append(findingKeys(fs[r.aiPane.at]), [2]string{"⏎", "open line"})
		}
		return [][2]string{{"y", "draft"}, {"n", "dismiss"}, {"⏎", "open line"}, {"a", "rerun"}, {"i", "ask"}}
	case railSend:
		return [][2]string{{"v", "verdict"}, {"b", "comment"}, {"space", "include"}, {"d", "remove"}, {"S", "send"}, {"esc", "rail"}}
	case railOverview, railPath, railStep, railFiles, railFile, railUnset:
	}
	return [][2]string{{"ctrl+d/u", "scroll"}, {"⏎", "review"}}
}

func (r *review) toggleRail(a *App) tea.Cmd {
	r.wb.railHidden = !r.wb.railHidden
	if r.wb.railHidden {
		var cmd tea.Cmd
		if len(r.pv.steps) == 0 {
			cmd = r.resume(a)
		}
		r.wb.inDiff = len(r.pv.steps) > 0
		a.setFocus("workbench", r.workbenchPanes(a), "diff")
		return tea.Batch(cmd, r.markSeen(a))
	}
	if r.showsDiff() {
		a.setFocus("workbench", r.workbenchPanes(a), "diff")
	} else {
		a.setFocus("workbench", r.workbenchPanes(a), "review")
	}
	return nil
}

func (r *review) focusRail(a *App) {
	r.wb.from = railUnset
	r.wb.railHidden = false
	r.wb.inDiff = false
	a.setFocus("workbench", r.workbenchPanes(a), "review")
}

func (r *review) focusFirstFinding(a *App) tea.Cmd {
	r.aiPane.at, r.aiPane.top = 0, 0
	return r.openPane(a, railAI)
}

func (r *review) visiblePathRows() (map[int][]reviewing.CallRow, int) {
	byPath := map[int][]reviewing.CallRow{}
	drawn := map[string]bool{}
	skipped := map[string]bool{}
	limit := r.limit()
	for i, p := range r.PathList() {
		if r.SinceOnly && !r.PathSince(p) {
			continue
		}
		if !r.pathOpen(p.ID) {
			continue
		}
		byPath[i] = reviewing.TrimCallRows(r.CallRows(p), limit, drawn, skipped)
	}
	for id := range drawn {
		delete(skipped, id)
	}
	return byPath, len(skipped)
}

func (r *review) railItems() []railItem {
	byPath, _ := r.visiblePathRows()
	return r.railItemsWith(byPath)
}

func (r *review) railItemsWith(byPath map[int][]reviewing.CallRow) []railItem {
	items := []railItem{{kind: railOverview}}
	items = append(items, r.needsYouItems()...)
	items = append(items, railItem{kind: railAI}, railItem{kind: railThreads}, railItem{kind: railCommits}, railItem{kind: railSend})

	for i, p := range r.PathList() {
		if r.SinceOnly && !r.PathSince(p) {
			continue
		}
		items = append(items, railItem{kind: railPath, path: i})
		if r.pathOpen(p.ID) {
			for k, c := range byPath[i] {
				items = append(items, railItem{kind: railStep, path: i, row: c.At, targetRow: c.TargetAt, stepAt: k})
			}
		}
	}

	files := r.FileGroups()
	groups := []struct {
		name  string
		files []string
	}{{"tests", files[reviewing.Group("tests")]}, {"unpathed", files[reviewing.Group("unpathed")]}, {"unbuilt", files[reviewing.Group("unbuilt")]}, {"hidden", r.hidden()}}
	for _, g := range groups {
		if len(g.files) == 0 {
			continue
		}
		items = append(items, railItem{kind: railFiles, group: g.name})
		if r.groupOpen(g.name) {
			for _, f := range g.files {
				items = append(items, railItem{kind: railFile, group: g.name, file: f})
			}
		}
	}
	return items
}

func (r *review) needsYouItems() []railItem {
	var out []railItem
	if r.Pull != nil {
		var drafts []railItem
		for _, t := range r.Pull.Threads {
			if reviewing.WaitsOnYou(t, r.viewer) {
				out = append(out, railItem{kind: railThread, threadID: t.ID})
				continue
			}
			if !t.Resolved && r.unsentReplies(t) > 0 {
				drafts = append(drafts, railItem{kind: railThread, threadID: t.ID})
			}
		}
		out = append(out, drafts...)
	} else if r.stored != nil {
		for i := range r.stored.Threads {
			st := &r.stored.Threads[i]
			if !st.Resolved && st.Answered {
				out = append(out, railItem{kind: railThread, threadID: st.ID, storedThr: st})
			}
		}
	}

	if r.hasDelta() {
		out = append(out, railItem{kind: railSince})
	}

	for _, f := range r.OpenFindings() {
		if r.shownKind(f) == store.KindBlocking {
			out = append(out, railItem{kind: railFinding, findingID: f.ID})
		}
	}
	return out
}

func (r *review) hasDelta() bool {
	if r.quietPush() {
		return false
	}
	if r.hasSince() {
		return true
	}
	if r.State.ReviewedHead != "" && r.Opened != nil && r.State.ReviewedHead != r.Opened.Commits.Head {
		return true
	}
	return r.stored != nil && len(r.stored.Since) > 0
}

// holdRail runs do and keeps the rail's cursor on the item it was on when do
// adds or removes items above it, such as a thread leaving needs you once
// it is resolved. A cursor do moved stays where do put it.
func (r *review) holdRail(do func() tea.Cmd) tea.Cmd {
	at, was := r.wb.cursor, r.currentRailItem()
	cmd := do()
	if r.wb.cursor != at || r.currentRailItem() == was {
		return cmd
	}
	for i, it := range r.railItems() {
		if it == was {
			r.wb.cursor = i
			break
		}
	}
	return cmd
}

func (r *review) currentRailItem() railItem {
	items := r.railItems()
	if len(items) == 0 {
		return railItem{kind: railOverview}
	}
	idx := max(0, min(r.wb.cursor, len(items)-1))
	return items[idx]
}

func (r *review) findingByID(id string) (store.Finding, bool) {
	if r.State.AI == nil {
		return store.Finding{}, false
	}
	for _, f := range r.State.AI.Findings {
		if f.ID == id {
			return f, true
		}
	}
	return store.Finding{}, false
}

func (r *review) threadByID(id string) (forge.Thread, bool) {
	if r.Pull == nil {
		return forge.Thread{}, false
	}
	for _, t := range r.Pull.Threads {
		if t.ID == id {
			return t, true
		}
	}
	return forge.Thread{}, false
}

func (r *review) syncPreview(a *App) tea.Cmd {
	items := r.railItems()
	if len(items) == 0 {
		return nil
	}
	r.wb.cursor = max(0, min(r.wb.cursor, len(items)-1))
	r.wb.previewTop = 0
	r.wb.inDiff = false
	it := items[r.wb.cursor]
	switch it.kind {
	case railOverview, railSince, railCommits, railSend, railAI, railUnset:
		return nil
	case railThreads:
		return r.showThreads(a)
	case railThread:
		if t, ok := r.threadByID(it.threadID); ok && t.Path != "" && (t.Line > 0 || r.gone(t.Path) == "") {
			return a.loadDiff(t.Path)
		}
		if it.storedThr != nil && it.storedThr.Path != "" && it.storedThr.Line > 0 {
			return a.loadDiff(it.storedThr.Path)
		}
		return nil
	case railFinding:
		if f, ok := r.findingByID(it.findingID); ok && f.Path != "" {
			return a.loadDiff(f.Path)
		}
		return nil
	case railPath:
		return r.previewPath(a, it.path, -1)
	case railStep:
		target := it.row
		if target < 0 {
			target = it.targetRow
		}
		return r.previewPath(a, it.path, target)
	case railFiles:
		if it.group == "hidden" {
			return nil
		}
		files := r.FileGroups()[reviewing.Group(it.group)]
		if len(files) == 0 {
			return nil
		}
		return r.previewFiles(a, it.group, files[0])
	case railFile:
		if it.group == "hidden" {
			return nil
		}
		return r.previewFiles(a, it.group, it.file)
	}
	return nil
}

func (r *review) workbenchKey(a *App, cmd string) tea.Cmd {
	items := r.railItems()
	r.wb.cursor = max(0, min(r.wb.cursor, max(len(items)-1, 0)))
	cur := r.currentRailItem()

	switch cmd {
	case "j", "down":
		r.wb.cursor = min(r.wb.cursor+1, max(len(items)-1, 0))
		return r.syncPreview(a)
	case "k", "up":
		r.wb.cursor = max(r.wb.cursor-1, 0)
		return r.syncPreview(a)
	case "gg":
		r.wb.cursor = 0
		return r.syncPreview(a)
	case "G":
		r.wb.cursor = max(len(items)-1, 0)
		return r.syncPreview(a)
	case "ctrl+d":
		r.wb.previewTop += 8
		return nil
	case "ctrl+u":
		r.wb.previewTop = max(r.wb.previewTop-8, 0)
		return nil
	case "}":
		r.wb.previewTop = nextSection(r.wb.sections, r.wb.previewTop)
		return nil
	case "{":
		r.wb.previewTop = prevSection(r.wb.sections, r.wb.previewTop)
		return nil
	case "\\":
		return r.toggleRail(a)
	case "|h", "|k", "|j":
		return r.putPath(a, pathKeys[cmd])
	case "<":
		return a.resizeSidebar(-2)
	case ">":
		return a.resizeSidebar(2)
	case "=":
		return a.resizeSidebar(0)
	case "za":
		r.toggleFold(cur)
		return r.syncPreview(a)
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		n, _ := strconv.Atoi(cmd)
		shown := r.visiblePathIndices()
		if n >= 1 && n <= len(shown) {
			return r.openPath(a, shown[n-1], -1)
		}
		return nil
	case "gs":
		r.SinceOnly = !r.SinceOnly && r.hasSince()
		return r.syncPreview(a)
	case "R":
		r.SinceOnly = false
		return r.resume(a)
	case "N":
		r.openCompose("why you're here", store.Comment{}, -1, r.State.Note)
		r.popup.into = &r.State.Note
		r.popup.text.Edit()
		return nil
	case "e":
		if cur.kind == railOverview {
			r.openCompose("why you're here", store.Comment{}, -1, r.State.Note)
			r.popup.into = &r.State.Note
			r.popup.text.Edit()
		}
		return nil
	case "o":
		if cur.kind == railOverview {
			for _, fc := range r.failingChecks() {
				if fc.URL != "" {
					return openURL(a, fc.URL)
				}
			}
		}
		if r.Pull != nil && r.Pull.URL != "" {
			return openURL(a, r.Pull.URL)
		}
		if r.stored != nil && r.stored.URL != "" {
			return openURL(a, r.stored.URL)
		}
		return nil
	case "Y":
		if r.Pull != nil && r.Pull.URL != "" {
			return copyText(a, r.Pull.URL, "the pull request's link")
		}
		if r.stored != nil && r.stored.URL != "" {
			return copyText(a, r.stored.URL, "the pull request's link")
		}
		return nil
	case "a":
		return r.runAI(a)
	case "A":
		return r.focusFirstFinding(a)
	case "i":
		return r.openAsk(a)
	case "T", "C", "S":
		if cmd == "C" && cur.kind == railSince {
			r.markSince()
		}
		return r.openPane(a, paneKinds[cmd])
	case "h", "left":
		r.railOut(cur)
		return r.syncPreview(a)
	case "ctrl+p":
		r.openFinder()
		return nil
	case "mr":
		if cur.kind == railPath || cur.kind == railStep {
			return r.markPath(a, cur.path)
		}
		return nil
	case "u":
		if cur.kind == railThread || (len(r.ai.undo) == 0 && r.lastResolved != nil) {
			return r.undoResolve(a)
		}
		return r.undoFinding(a)
	}

	switch cur.kind {
	case railOverview:
		switch cmd {
		case "enter":
			return r.resume(a)
		case "r":
			if r.hasSince() {
				r.SinceOnly = true
			}
			return r.resume(a)
		}
	case railThread:
		switch cmd {
		case "r":
			if t, ok := r.threadByID(cur.threadID); ok {
				return r.reply(t, "")
			}
		case "x":
			if t, ok := r.threadByID(cur.threadID); ok {
				return r.resolve(a, t)
			}
		case "enter":
			path, line := r.threadLocation(cur)
			if path == "" {
				return nil
			}
			if why := r.gone(path); why != "" {
				a.warn(path + " was " + why + ": o opens the pull request on GitHub")
				return nil
			}
			if line == 0 {
				return tea.Sequence(r.openAtLine(a, path, 1), func() tea.Msg {
					return warningMsg("the thread is outdated: its line is gone, so the file opens at the top")
				})
			}
			return r.openAtLine(a, path, line)
		}
	case railSince:
		if cmd == "enter" || cmd == "r" {
			r.SinceOnly = r.hasSince()
			return r.resume(a)
		}
	case railFinding:
		f, ok := r.findingByID(cur.findingID)
		if !ok {
			return nil
		}
		switch cmd {
		case "y":
			saveCmd := r.keep(a, f)
			if len(r.needsYouItems()) == 0 {
				r.wb.cursor = 0
			}
			return tea.Batch(saveCmd, r.syncPreview(a))
		case "e":
			return r.keepEditing(a, f)
		case "n":
			saveCmd := r.dismiss(a, f)
			if len(r.needsYouItems()) == 0 {
				r.wb.cursor = 0
			}
			return tea.Batch(saveCmd, r.syncPreview(a))
		case "enter":
			if f.Path == "" {
				return nil
			}
			return r.openAtLine(a, f.Path, max(f.Line, 1))
		}
	case railPath:
		switch cmd {
		case "enter", "l", "right":
			return r.openPath(a, cur.path, -1)
		case "r":
			return r.resume(a)
		}
	case railStep:
		switch cmd {
		case "enter", "l", "right":
			target := cur.row
			if target < 0 {
				target = cur.targetRow
			}
			return r.openPath(a, cur.path, target)
		case "r":
			return r.resume(a)
		}
	case railFiles:
		if cmd == "enter" || cmd == "l" || cmd == "right" {
			r.toggleFold(cur)
			return r.syncPreview(a)
		}
	case railFile:
		if (cmd == "enter" || cmd == "l" || cmd == "right") && cur.group != "hidden" {
			return r.openFiles(a, cur.group, cur.file)
		}
	case railThreads, railCommits, railSend, railAI:
		if cmd == "enter" || cmd == "l" || cmd == "right" {
			return r.openPane(a, cur.kind)
		}
	case railUnset:
	}
	return nil
}

// paneKinds are the keys that open the review group's panes from anywhere
// in the workbench.
var paneKinds = map[string]railKind{"T": railThreads, "C": railCommits, "S": railSend, "A": railAI}

// openPane puts the rail's cursor on a pane of the review group and gives
// that pane the focus.
func (r *review) openPane(a *App, kind railKind) tea.Cmd {
	for i, it := range r.railItems() {
		if it.kind == kind {
			r.wb.cursor = i
		}
	}
	r.wb.inDiff = false
	r.wb.previewTop = 0
	a.setFocus("workbench", r.workbenchPanes(a), r.rightName())
	switch kind {
	case railThreads:
		return r.showThreads(a)
	case railCommits:
		if r.commits == nil {
			return a.loadCommits()
		}
	case railAI:
		return r.showFinding(a)
	case railOverview, railThread, railSince, railFinding, railPath, railStep, railFiles, railFile, railSend, railUnset:
	}
	return nil
}

// markSince marks the run of commits after the last reviewed head in the
// commits pane, with the cursor on the newest.
func (r *review) markSince() {
	for i, c := range r.commits {
		if c.ID == r.State.ReviewedHead && i+1 < len(r.commits) {
			r.cl = commitList{listCursor: listCursor{at: len(r.commits) - 1}, mark: i + 1, marking: true}
			return
		}
	}
}

// railOut answers h in the rail: an unfolded node folds, and a row inside
// one goes up to it.
func (r *review) railOut(cur railItem) {
	switch cur.kind {
	case railStep, railFile:
		for i := r.wb.cursor; i >= 0; i-- {
			if it := r.railItems()[i]; it.kind == railPath || it.kind == railFiles {
				r.wb.cursor = i
				return
			}
		}
	case railPath:
		if paths := r.PathList(); cur.path < len(paths) && r.pathOpen(paths[cur.path].ID) {
			r.toggleFold(cur)
		}
	case railFiles:
		if r.groupOpen(cur.group) {
			r.toggleFold(cur)
		}
	case railOverview, railThread, railSince, railFinding, railThreads, railCommits, railSend, railAI, railUnset:
	}
}

func (r *review) visiblePathIndices() []int {
	out := []int{}
	for i, p := range r.PathList() {
		if r.SinceOnly && !r.PathSince(p) {
			continue
		}
		out = append(out, i)
	}
	return out
}

func (r *review) pathOpen(id string) bool {
	if open, ok := r.wb.unfolded[id]; ok {
		return open
	}
	return r.wb.allOpen
}

func (r *review) toggleFold(cur railItem) {
	if r.wb.unfolded == nil {
		r.wb.unfolded = map[string]bool{}
	}
	switch cur.kind {
	case railPath, railStep:
		paths := r.PathList()
		if cur.path < 0 || cur.path >= len(paths) {
			return
		}
		key := paths[cur.path].ID
		r.wb.unfolded[key] = !r.pathOpen(key)
		if cur.kind == railStep && !r.wb.unfolded[key] {
			for i, it := range r.railItems() {
				if it.kind == railPath && it.path == cur.path {
					r.wb.cursor = i
					break
				}
			}
		}
	case railFiles, railFile:
		r.wb.unfolded[cur.group] = !r.groupOpen(cur.group)
		if cur.kind == railFile && !r.wb.unfolded[cur.group] {
			for i, it := range r.railItems() {
				if it.kind == railFiles && it.group == cur.group {
					r.wb.cursor = i
					break
				}
			}
		}
	case railOverview, railThread, railSince, railFinding, railThreads, railCommits, railSend, railAI, railUnset:
	}
}

func (r *review) threadLocation(it railItem) (string, int) {
	if t, ok := r.threadByID(it.threadID); ok {
		return t.Path, t.Line
	}
	if it.storedThr != nil {
		return it.storedThr.Path, it.storedThr.Line
	}
	return "", 0
}

func (r *review) failingChecks() []forge.Check {
	if r.Pull != nil && len(r.Pull.FailingChecks) > 0 {
		return r.Pull.FailingChecks
	}
	if r.stored != nil && len(r.stored.Failing) > 0 {
		out := make([]forge.Check, 0, len(r.stored.Failing))
		for _, c := range r.stored.Failing {
			out = append(out, forge.Check{Name: c.Name, State: "FAILURE", URL: c.URL})
		}
		return out
	}
	return nil
}

// --- rendering

func (r *review) workbenchLines(a *App, height int) []string {
	s := a.styles
	r.wb.diffExact = false
	if r.Opened == nil {
		if r.err != nil {
			return a.messageBox(box{title: r.title(), tone: toneStructure}, a.width, height, boxPlain, s.failed(errorText(r.err)))
		}
		return a.emptyBox(r.title(), toneStructure, a.width, height, boxPlain, nil, "opening")
	}

	panes := r.workbenchPanes(a)
	focus, _ := a.focusOf("workbench", panes)
	railFocused := focus.name == "review"
	rightFocused := !railFocused

	if a.width < narrowBelow {
		if railFocused && !r.wb.railHidden {
			return r.renderRailBox(a, a.width, height, boxFocused)
		}
		return r.renderRightBox(a, a.width, height, boxFocused, focus.name == "this line")
	}

	if r.wb.railHidden {
		state := boxPlain
		if len(panes) > 1 {
			state = boxFocused
		}
		out := r.renderRightBox(a, a.width, height, state, focus.name == "this line")
		return out
	}

	railState := boxDimmed
	rightState := boxFocused
	if railFocused {
		railState = boxFocused
		rightState = boxDimmed
	} else if !rightFocused {
		rightState = boxPlain
	}
	if band := r.bandRows(a, height); band > 0 {
		rail := r.renderRailBox(a, a.width, band, railState)
		code := r.renderRightBox(a, a.width, height-band, rightState, focus.name == "this line")
		if a.pathAt(r.pv.side) == config.PlaceTop {
			return append(rail, code...)
		}
		return append(code, rail...)
	}

	sideW := a.reviewSidebar(a.width)
	rightW := max(a.width-sideW-1, 8)
	railBox := r.renderRailBox(a, sideW, height, railState)
	rightBox := r.renderRightBox(a, rightW, height, rightState, focus.name == "this line")
	r.wb.diffExact = r.showsDiff() && rightW >= 20
	return a.besideExact(1, railBox, sideW, rightBox, rightW)
}

func (r *review) renderRailBox(a *App, w, height int, state boxState) []string {
	s := a.styles
	inner := max(w-4, 8)
	room := max(height-2, 4)

	r.graphLimit = a.opts.Config.GraphLimit()
	byPath, skippedCount := r.visiblePathRows()
	items := r.railItemsWith(byPath)
	r.wb.cursor = max(0, min(r.wb.cursor, max(len(items)-1, 0)))

	rows := []string{}
	cursorRow := 0
	needsHeaderDrawn := false
	pathsHeaderDrawn := false
	var lastDir []string
	groupDrawn := false
	needsCount := len(r.needsYouItems())
	breaking := r.breakingNodes()

	for i, it := range items {
		isCur := i == r.wb.cursor && state != boxDimmed
		first := len(rows)
		switch it.kind {
		case railOverview:
			badge := ""
			if fc := r.failingChecks(); len(fc) > 0 {
				badge = s.danger.Bold(true).Render(fmt.Sprintf(" ✗%d", len(fc)))
			} else if r.aiRun != aiIdle {
				badge = s.muted.Render(" ◆…")
			}
			label := "  overview"
			if isCur {
				label = "▸ overview"
			}
			style := s.body
			if isCur {
				style = s.cursor.Bold(true)
			}
			avail := max(inner-lipgloss.Width(badge), 4)
			rows = append(rows, style.Render(cell(label, avail, false))+badge)

		case railThread, railSince, railFinding:
			if !needsHeaderDrawn {
				needsHeaderDrawn = true
				rows = append(rows, "", s.railHeading(s.warn.Bold(true).Render(fmt.Sprintf("needs you (%d)", needsCount))))
			}
			first = len(rows)
			rows = append(rows, r.renderNeedsYouRow(a, it, isCur, inner))

		case railThreads, railCommits, railSend, railAI:
			if !groupDrawn {
				groupDrawn = true
				rows = append(rows, "", s.railHeading(s.accentBold.Render("review")))
			}
			first = len(rows)
			name, info := r.paneRow(it.kind)
			style := s.body
			if isCur {
				style = s.cursor
			}
			rows = append(rows, style.Render(sideRow(isCur, "", name, info, inner)))

		case railPath:
			if !pathsHeaderDrawn {
				pathsHeaderDrawn = true
				rows = append(rows, r.pathsHeader(a, inner)...)
			}
			first = len(rows)
			p := r.PathList()[it.path]
			done, all := r.PathProgress(p)
			fold := "▸"
			if r.pathOpen(p.ID) {
				fold = "▾"
			}
			info := fmt.Sprintf(" %d/%d", done, all)
			if r.pathHasFinding(p) {
				info = " ◆" + info
			}
			label := fmt.Sprintf("%s %d  %s", fold, it.path+1, r.PathName(p))
			style := s.body
			if isCur {
				style = s.cursor
			}
			avail := max(inner-lipgloss.Width(info), 4)
			rows = append(rows, style.Render(cell(label, avail, false))+s.muted.Render(info))

		case railStep:
			p := r.PathList()[it.path]
			kept := byPath[it.path]
			at := it.stepAt
			if at < 0 || at >= len(kept) {
				continue
			}
			if kept[at].ChangedType && (at == 0 || !kept[at-1].ChangedType) {
				rows = append(rows, s.muted.Render(clip("  changed types", inner)))
			}
			first = len(rows)
			currentAt := -1
			if r.diffFocused(a) && r.pv.pathID == p.ID && r.pv.at < len(r.pv.steps) {
				curRow := r.pv.steps[r.pv.at].row
				for k, c := range kept {
					if c.At >= 0 && c.At == curRow {
						currentAt = k
						break
					}
				}
			}
			onRoute := route(kept, currentAt)
			drawn := r.drawRow(a, kept, at, addedEdges(p), breaking, "  ", inner, onRoute, at == currentAt, isCur)
			if s.page {
				drawn[0] = r.withStepSize(a, drawn[0], kept[at], inner, isCur)
			}
			rows = append(rows, drawn...)

		case railFiles:
			if !pathsHeaderDrawn {
				pathsHeaderDrawn = true
				rows = append(rows, r.pathsHeader(a, inner)...)
				if len(r.PathList()) == 0 {
					rows = append(rows, r.emptyPathsLine(a, inner))
				}
			}
			first = len(rows)
			names := map[string]string{"tests": "test files", "unpathed": "files no path reaches", "unbuilt": "not in this build", "hidden": "hidden files"}
			if len(r.PathList()) == 0 {
				names["unpathed"] = "files"
			}
			lastDir = nil
			n := len(r.FileGroups()[reviewing.Group(it.group)])
			if it.group == "hidden" {
				n = len(r.hidden())
			}
			fold := "▸"
			if r.groupOpen(it.group) {
				fold = "▾"
			}
			style := s.body
			if isCur {
				style = s.cursor
			}
			info := fmt.Sprintf(" %d", n)
			avail := max(inner-lipgloss.Width(info), 4)
			rows = append(rows, style.Render(cell(fold+" "+names[it.group], avail, false))+s.muted.Render(info))

		case railFile:
			var dirRows []string
			dirRows, lastDir = r.treeDirs(a, it.file, lastDir, inner)
			rows = append(rows, dirRows...)
			first = len(rows)
			rows = append(rows, r.treeFile(a, it, isCur, inner))

		case railUnset:
		}
		if i == r.wb.cursor {
			cursorRow = first
		}
		a.mark(target{pane: "review", row: i}, rows[first:])
	}

	if !pathsHeaderDrawn {
		rows = append(append(rows, r.pathsHeader(a, inner)...), r.emptyPathsLine(a, inner))
	}
	if skippedCount > 0 {
		rows = append(rows, s.muted.Render(fmt.Sprintf("  +%d more functions", skippedCount)))
	}

	rows = a.scrollList("review", rows, cursorRow, room)
	for len(rows) < room {
		rows = append(rows, "")
	}

	tag := r.shortScope()
	if seen, total := r.SeenCount(); total > 0 {
		tag += fmt.Sprintf(" · %d/%d seen", seen, total)
	}
	var keys [][2]string
	if state == boxFocused {
		keys = r.railPaneKeys()
	}
	out := a.render(box{title: "review", tag: tag, tone: toneContext, rows: rows, keys: keys}, w, state)
	a.mark(target{pane: "review", row: -1}, out)
	return out
}

// paneRow is a review group row's name and what it counts.
func (r *review) paneRow(kind railKind) (string, string) {
	switch kind {
	case railThreads:
		switch {
		case r.target.Pull == nil:
			return "threads", "—"
		case r.Pull == nil:
			return "threads", "…"
		}
		open, waiting := 0, 0
		for _, t := range r.allThreads() {
			if !t.Resolved {
				open++
			}
			if reviewing.WaitsOnYou(t, r.viewer) {
				waiting++
			}
		}
		if waiting > 0 {
			return "threads", fmt.Sprintf("%d waiting", waiting)
		}
		return "threads", fmt.Sprintf("%d open", open)
	case railCommits:
		if r.commits == nil {
			return "commits", "…"
		}
		return "commits", strconv.Itoa(len(r.commits))
	case railSend:
		return "comments", fmt.Sprintf("%d to send", len(r.selected()))
	case railAI:
		switch {
		case r.aiRun != aiIdle:
			return "ai", "◆…"
		case r.State.AI == nil:
			return "ai", "—"
		}
		return "ai", r.aiCounts()
	case railOverview, railThread, railSince, railFinding, railPath, railStep, railFiles, railFile, railUnset:
	}
	return "", ""
}

// pathsHeader names the languages missing from the paths under it.
func (r *review) pathsHeader(a *App, inner int) []string {
	s := a.styles
	label := "paths"
	if r.SinceOnly {
		label = "paths · Δ only"
	} else if n := len(r.visiblePathIndices()); n > 0 {
		label = fmt.Sprintf("paths (%d)", n)
	}
	rows := []string{"", s.railHeading(s.accentBold.Render(clip(label, inner)))}
	if r.Paths != nil {
		for _, f := range r.Paths.Failed {
			rows = append(rows, s.body.Render("  ")+s.failed(clip(noPaths(f), inner-4)))
		}
	}
	return rows
}

func noPaths(f protocol.FailedLanguage) string {
	return "no " + f.Language + " paths: " + f.Reason
}

func (r *review) emptyPathsLine(a *App, inner int) string {
	s := a.styles
	if r.failed != nil {
		return s.body.Render("  ") + s.failed(clip("no paths: "+r.failed.Error.Message, inner-4))
	}
	return s.muted.Render(clip("  "+a.pathsLine(), inner))
}

func (r *review) pathHasFinding(p protocol.Path) bool {
	open := r.OpenFindings()
	return slices.ContainsFunc(p.Rows, func(row protocol.Row) bool {
		return hasFinding(r.Nodes[row.Node], open)
	})
}

// hasFinding reports whether one of findings is on n, a function the change
// touches.
func hasFinding(n protocol.Node, findings []store.Finding) bool {
	return n.Status != protocol.NodeContext && slices.ContainsFunc(findings, func(f store.Finding) bool {
		return f.Path == n.Path && f.Line >= n.Lines[0] && f.Line <= n.Lines[1]
	})
}

func (r *review) renderNeedsYouRow(a *App, it railItem, isCur bool, inner int) string {
	s := a.styles
	style := s.body
	if isCur {
		style = s.cursor
	}
	switch it.kind {
	case railThread:
		who, where, draft := "", "", false
		if t, ok := r.threadByID(it.threadID); ok {
			if len(t.Comments) > 0 {
				who = t.Comments[len(t.Comments)-1].Author
			}
			where = t.Path
			if t.Line > 0 {
				where = fmt.Sprintf("%s:%d", t.Path, t.Line)
			}
			draft = r.unsentReplies(t) > 0
		} else if it.storedThr != nil {
			who = it.storedThr.LastBy
			where = it.storedThr.Path
			if it.storedThr.Line > 0 {
				where = fmt.Sprintf("%s:%d", it.storedThr.Path, it.storedThr.Line)
			}
		}
		prefix := "● " + who
		if draft {
			prefix += " ✎"
		}
		loc := " · " + clipLeft(where, max(inner-lipgloss.Width(prefix)-3, 6))
		if isCur {
			return style.Render(cell(prefix+loc, inner, false))
		}
		pad := max(inner-lipgloss.Width(prefix)-lipgloss.Width(loc), 0)
		return s.warn.Render("● ") + s.body.Render(strings.TrimPrefix(prefix, "● ")) + s.muted.Render(loc) + spaces(pad)

	case railSince:
		label := "Δ changes since " + short(r.State.ReviewedHead)
		if lines := r.sinceLines(a, inner); len(lines) > 0 {
			label = fmt.Sprintf("Δ %s since %s", count(len(lines), "commit"), short(r.State.ReviewedHead))
		}
		if isCur {
			return style.Render(cell(label, inner, false))
		}
		return s.accentBold.Render(cell(label, inner, false))

	case railFinding:
		f, ok := r.findingByID(it.findingID)
		if !ok {
			return ""
		}
		kind := r.shownKind(f)
		mark, sevStyle := findingStyle(s, kind)
		where := clipLeft(reviewing.FindingWhere(f), max(inner/2, 8))
		text := clip(firstLine(f.Text), max(inner-lipgloss.Width(where)-4, 6))
		if isCur {
			return style.Render(cell(mark+" "+text+" "+where, inner, false))
		}
		left := sevStyle.Bold(true).Render(mark+" ") + s.body.Render(text)
		right := s.muted.Render(" " + where)
		pad := max(inner-lipgloss.Width(left)-lipgloss.Width(right), 0)
		return left + spaces(pad) + right

	case railOverview, railPath, railStep, railFiles, railFile, railThreads, railCommits, railSend, railAI, railUnset:
	}
	return ""
}

func (r *review) renderRightBox(a *App, w, height int, state boxState, lineFocused bool) []string {
	out := r.rightBox(a, w, height, state, lineFocused)
	a.mark(target{pane: r.rightName(), row: -1}, out)
	return out
}

func (r *review) rightBox(a *App, w, height int, state boxState, lineFocused bool) []string {
	r.wb.sections = nil
	var keys [][2]string
	if state == boxFocused {
		keys = r.rightPaneKeys()
	}
	if r.showsDiff() {
		chips := r.enterChips(a, r.lines(a))
		rows, exact := r.diffRows(a, w-4, max(height-2, 1), lineFocused, chips)
		return a.render(box{
			title: r.chain(),
			tag:   r.diffTag(a),
			tone:  toneStructure,
			rows:  rows,
			exact: exact && w >= 8,
			keys:  keys,
		}, w, state)
	}

	cur := r.currentRailItem()
	switch cur.kind {
	case railThreads:
		return r.renderThreadsPane(a, w, height, state, keys)
	case railCommits:
		return r.renderCommitsPane(a, w, height, state, keys)
	case railSend:
		return r.renderSendPane(a, w, height, state, keys)
	case railAI:
		return r.renderAIPane(a, w, height, state, keys)
	case railThread:
		return r.renderThreadPreviewBox(a, cur, w, height, state, keys)
	case railSince:
		return r.renderSincePreviewBox(a, w, height, state, keys)
	case railFinding:
		return r.renderFindingPreviewBox(a, cur, w, height, state, keys)
	case railFiles:
		return r.renderHiddenFilesBox(a, w, height, state, keys)
	case railOverview, railPath, railStep, railFile, railUnset:
	}
	return r.renderOverviewBox(a, w, height, state, keys)
}

func (r *review) renderOverviewBox(a *App, w, height int, state boxState, keys [][2]string) []string {
	s := a.styles
	inner := max(w-4, 16)
	proseW := min(inner, proseMax)
	room := max(height-2, 4)

	seen, total := r.SeenCount()
	statusParts := []string{fmt.Sprintf("%d of %s seen", seen, count(total, "hunk")), a.pathsLine()}
	if v := r.State.Verdict; v != "" {
		statusParts = append([]string{string(v)}, statusParts...)
	}
	if h := r.State.ReviewedHead; h != "" {
		statusParts = append(statusParts, "reviewed at "+short(h))
	}
	head := []string{
		r.scopeLine(a),
		r.bar(a, seen, total) + s.muted.Render("  "+strings.Join(statusParts, " · ")),
	}
	if why := r.folderEmpty(); why != "" {
		head = append(head, "", s.body.Render(why))
	}
	b := sectioned{s: s, w: inner, rows: head}

	var checks []string
	for _, fc := range r.failingChecks() {
		line := s.danger.Render("  ✗ ") + s.body.Render(fc.Name)
		if fc.URL != "" {
			line += s.muted.Render("  " + clipLeft(fc.URL, max(inner-lipgloss.Width(fc.Name)-8, 12)))
		}
		checks = append(checks, line)
	}
	b.add("✗", "failing checks", strconv.Itoa(len(checks)), checks)

	var why []string
	if r.stored != nil && r.stored.Reason != "" {
		why = append(why, wrapIn(s.body, r.stored.Reason, proseW)...)
	}
	if r.State.Note != "" {
		for i, l := range wrapIn(s.body, r.State.Note, max(proseW-6, 16)) {
			label := "      "
			if i == 0 {
				label = "note  "
			}
			why = append(why, s.muted.Render(label)+l)
		}
	}
	if away := r.awayLine(); away != "" {
		why = append(why, wrapIn(s.warn, away, proseW)...)
	}
	for _, att := range r.attention() {
		why = append(why, wrapIn(s.warn, att, proseW)...)
	}
	b.add("⚑", "why you're here", "", why)
	b.add("✎", "notes", strconv.Itoa(len(r.State.Notes)), r.noteLines(a, proseW))

	api := r.projectionLines(a, "api", inner)
	b.add("⇄", "public api", count(len(r.entries("api")), "change"), api)
	deps := r.projectionLines(a, "dependencies", inner)
	b.add("⧉", "dependencies", count(len(r.entries("dependencies")), "change"), deps)

	b.add("◆", "ai", r.aiCounts(), r.aiOverviewLines(a, inner))

	body := ""
	switch {
	case r.Pull != nil && strings.TrimSpace(r.Pull.Body) != "":
		body = strings.TrimSpace(r.Pull.Body)
	case r.stored != nil && strings.TrimSpace(r.stored.Body) != "":
		body = strings.TrimSpace(r.stored.Body)
	}
	if body != "" {
		b.add("≡", "description", "", s.markdown(body, inner))
	}

	if r.quietPush() {
		b.add("Δ", "since your review", "", []string{s.muted.Render(clip("  new commits, but nothing this review changes: a merge, a rebase or formatting", inner))})
	} else if since := r.sinceLines(a, inner); len(since) > 0 {
		headLabel := "last review"
		if r.State.ReviewedHead != "" {
			headLabel = short(r.State.ReviewedHead)
		}
		b.add("Δ", "commits since "+headLabel, "", since)
	}

	rows := b.rows
	r.wb.sections = b.starts
	r.wb.previewTop = min(max(r.wb.previewTop, 0), max(len(rows)-room, lastOf(b.starts)))
	rows = slicePreview(append(rows, make([]string, room)...), r.wb.previewTop, room)
	return a.render(box{
		title: r.title(),
		tag:   strings.Join(r.meta(), " · "),
		tone:  toneContext,
		rows:  rows,
		keys:  keys,
		hint:  sectionsHint,
	}, w, state)
}

func (r *review) renderThreadPreviewBox(a *App, it railItem, w, height int, state boxState, keys [][2]string) []string {
	s := a.styles
	inner := max(w-4, 16)
	room := max(height-2, 4)

	if t, ok := r.threadByID(it.threadID); ok {
		var rows []string
		hint := [][2]string{{"r", "reply"}, {"x", "resolve"}, {"⏎", "open line"}, {"ctrl+d/u", "scroll"}}
		if why := r.gone(t.Path); why != "" {
			hint = [][2]string{{"r", "reply"}, {"x", "resolve"}, {"o", "GitHub"}, {"ctrl+d/u", "scroll"}}
			rows = append(a.callout("outdated: this file was "+why,
				[]string{"o opens the pull request on GitHub, where the thread keeps its code"}, inner), "")
		} else if t.Line == 0 {
			hint[2][1] = "open file"
			rows = append(a.callout("outdated: later commits changed this line",
				[]string{"⏎ opens " + t.Path + " at the top · o opens the pull request"}, inner), "")
		}
		if t.Path != "" && t.Line > 0 {
			snippetRoom := min(max(room/3, 4), 8)
			f := store.Finding{Path: t.Path, Line: t.Line}
			rows = append(rows, r.findingDiffLines(a, f, inner, snippetRoom, 0)...)
			rows = append(rows, s.border.Render(strings.Repeat("─", inner)))
		}
		talk := r.conversation(a, t, inner)
		rows = append(rows, talk...)
		r.wb.previewTop = min(r.wb.previewTop, max(len(rows)-room, 0))
		rows = slicePreview(rows, r.wb.previewTop, room)
		return a.render(box{
			title: threadTitle(t),
			tone:  threadTone(t),
			rows:  rows,
			keys:  keys,
			hint:  hint,
		}, w, state)
	}

	var rows []string
	title := "thread"
	if st := it.storedThr; st != nil {
		title = st.Path
		if st.Line > 0 {
			title = fmt.Sprintf("%s:%d", st.Path, st.Line)
		}
		rows = append(rows, s.accentBold.Render(st.LastBy)+s.muted.Render(" answered this thread"))
		if st.First != "" {
			rows = append(rows, "", s.muted.Render("started with: ")+s.body.Render(st.First))
		}
		if r.pullErr != nil {
			rows = append(rows, "", s.failed("GitHub: "+errorText(r.pullErr)))
		} else {
			rows = append(rows, "", s.muted.Render("reading full conversation from GitHub…"))
		}
	}
	r.wb.previewTop = min(r.wb.previewTop, max(len(rows)-room, 0))
	rows = slicePreview(rows, r.wb.previewTop, room)
	return a.render(box{title: title, tone: toneAttention, rows: rows, keys: keys, hint: previewHint}, w, state)
}

func (r *review) renderSincePreviewBox(a *App, w, height int, state boxState, keys [][2]string) []string {
	s := a.styles
	inner := max(w-4, 16)
	room := max(height-2, 4)
	var rows []string

	if since := r.sinceLines(a, inner); len(since) > 0 {
		rows = append(rows, s.muted.Render("commits pushed since your review"))
		rows = append(rows, since...)
	}
	var touched []string
	for _, n := range r.ChangedNodes() {
		if reviewing.NewSince(n.Since) {
			touched = append(touched, fmt.Sprintf("  %s  %s", n.Short, n.Path))
		}
	}
	if len(touched) > 0 {
		if len(rows) > 0 {
			rows = append(rows, "")
		}
		rows = append(rows, s.muted.Render("changed declarations"))
		for _, line := range touched {
			rows = append(rows, s.body.Render(clip(line, inner)))
		}
	}
	if len(rows) == 0 {
		rows = append(rows, s.muted.Render("press ⏎ to filter paths to changes since "+short(r.State.ReviewedHead)))
	}
	r.wb.previewTop = min(r.wb.previewTop, max(len(rows)-room, 0))
	rows = slicePreview(rows, r.wb.previewTop, room)
	return a.render(box{
		title: "since " + short(r.State.ReviewedHead),
		tone:  toneContext,
		rows:  rows,
		keys:  keys,
		hint:  previewHint,
	}, w, state)
}

func (r *review) renderFindingPreviewBox(a *App, it railItem, w, height int, state boxState, keys [][2]string) []string {
	inner := max(w-4, 16)
	room := max(height-2, 4)
	f, ok := r.findingByID(it.findingID)
	if !ok {
		return a.render(box{title: "ai finding", tone: toneAI, rows: make([]string, room), keys: keys}, w, state)
	}
	rows := r.findingPreview(a, f, inner, room, &r.wb.previewTop)
	for len(rows) < room {
		rows = append(rows, "")
	}
	rows = rows[:room]
	return a.render(box{
		title: "ai finding · " + reviewing.FindingWhere(f),
		tone:  toneAI,
		rows:  rows,
		keys:  keys,
		hint:  previewHint,
	}, w, state)
}

func (r *review) renderHiddenFilesBox(a *App, w, height int, state boxState, keys [][2]string) []string {
	s := a.styles
	inner := max(w-4, 16)
	room := max(height-2, 4)
	rows := []string{s.muted.Render("ignored by review.ignore in config.toml"), ""}
	for _, f := range r.hidden() {
		rows = append(rows, s.body.Render("  "+clipLeft(f, inner-2)))
	}
	r.wb.previewTop = min(r.wb.previewTop, max(len(rows)-room, 0))
	rows = slicePreview(rows, r.wb.previewTop, room)
	return a.render(box{title: "hidden files", tone: toneNeutral, rows: rows, keys: keys, hint: previewHint}, w, state)
}

// previewHint is what a preview answers while the rail has the focus.
var previewHint = [][2]string{{"ctrl+d/u", "scroll"}}

// sectionsHint is previewHint for a pane whose sections { and } jump between.
var sectionsHint = [][2]string{{"ctrl+d/u", "scroll"}, {"{ }", "section"}}

func slicePreview(rows []string, top, room int) []string {
	if len(rows) == 0 {
		return make([]string, max(room, 0))
	}
	maxTop := max(len(rows)-room, 0)
	start := min(max(top, 0), maxTop)
	out := append([]string(nil), rows[start:min(start+room, len(rows))]...)
	for len(out) < room {
		out = append(out, "")
	}
	return out
}
