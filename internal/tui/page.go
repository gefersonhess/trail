package tui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/config"
)

// Page is what a web page draws in place of the terminal's screen: the same
// boxes and rows, without borders, colours or positions, which are the
// page's to choose (ADR 0043).
type Page struct {
	Head PageHead `json:"head"`
	// Columns are the boxes on screen, left to right.
	Columns []PageColumn `json:"columns"`
	Popup   *PagePopup   `json:"popup"`
	Notes   []PageNote   `json:"notes"`
	Foot    PageFoot     `json:"foot"`
	// Suggestions are the agent's, which the chat shows too.
	Suggestions []PageSuggestion `json:"suggestions"`
	// Pictures are the images its rows show, by id.
	Pictures map[uint32]PagePicture `json:"-"`
}

// PageHead is the bar over the boxes.
type PageHead struct {
	Tabs   []string `json:"tabs"`
	Tab    int      `json:"tab"`
	Title  string   `json:"title"`
	Meta   []string `json:"meta"`
	Checks string   `json:"checks,omitempty"`
	// Busy is what the AI is doing.
	Busy string `json:"busy,omitempty"`
	// Send says the review can go out from here.
	Send bool `json:"send,omitempty"`
	// RailPosition says whether the review's call tree is in the sidebar or
	// on top ("sidebar" or "top").
	RailPosition string `json:"railPosition,omitempty"`
	// Theme is the selected theme name, and Palette its colours when not
	// using the terminal's own.
	Theme   string            `json:"theme,omitempty"`
	Palette map[string]string `json:"palette,omitempty"`
}

// PageColumn is boxes one over the other, W cells wide; the last column
// takes what is left.
type PageColumn struct {
	W     int       `json:"w"`
	Boxes []PageBox `json:"boxes"`
}

type PageBox struct {
	Name    string      `json:"name"`
	Title   string      `json:"title"`
	Tag     string      `json:"tag,omitempty"`
	Tone    string      `json:"tone"`
	Focused bool        `json:"focused,omitempty"`
	Keys    [][2]string `json:"keys,omitempty"`
	// Height is how many rows the box has room for; Rows leaves out the blank
	// ones at the end.
	Height int       `json:"h"`
	Rows   []PageRow `json:"rows"`
	// Selected is the last row of the lines selected in the box, or -1.
	Selected int `json:"selected"`

	hits [][]hit
}

type PageRow struct {
	Kind string `json:"k,omitempty"`
	// Back is the background of the whole row.
	Back  string     `json:"b,omitempty"`
	Spans []PageSpan `json:"s,omitempty"`
	// Other is the right half of a row in two halves.
	Other     []PageSpan `json:"o,omitempty"`
	OtherBack string     `json:"ob,omitempty"`
	// Tree carries structured call-tree row metadata for the web UI, so the
	// page can draw SVG icons, CSS spine guides and badges instead of TUI
	// box-drawing characters.
	Tree *PageTreeStep `json:"tree,omitempty"`
}

type PageTreeStep struct {
	// Role is "entry", "pass", "group", "chain", "changed", "added", "deleted".
	Role string `json:"role"`
	// Spine is "line", "branch", "last", "join", or "" for the root.
	Spine       string `json:"spine,omitempty"`
	BranchDepth int    `json:"depth,omitempty"`
	OnRoute     bool   `json:"route,omitempty"`
	Active      bool   `json:"active,omitempty"`
	Cursor      bool   `json:"cursor,omitempty"`
	Seen        bool   `json:"seen,omitempty"`
	Method      string `json:"method"`
	Receiver    string `json:"recv,omitempty"`
	Added       int    `json:"add,omitempty"`
	Removed     int    `json:"del,omitempty"`
	Badge       string `json:"badge,omitempty"`
	Since       bool   `json:"since,omitempty"`
	Finding     bool   `json:"finding,omitempty"`
	Async       bool   `json:"async,omitempty"`
	Interface   string `json:"iface,omitempty"`
}

// PageSpan is a stretch of text in one style.
type PageSpan struct {
	Text string
	// Class is the style, as names of the palette's colours: "muted",
	// "b-panel" for a background, "bold", "under", "invert".
	Class string
	// Cells is how wide the text is when a browser's font may not know, or 0
	// when each character takes one cell.
	Cells int
	// Picture is what is drawn over the cells in place of Text.
	Picture *PageSlice
}

func (s PageSpan) MarshalJSON() ([]byte, error) {
	parts := []any{s.Text, s.Class}
	if s.Cells > 0 {
		parts = append(parts, s.Cells)
	}
	if s.Picture != nil {
		parts = append(parts, [2]int{int(s.Picture.ID), s.Picture.Row})
	}
	data, err := json.Marshal(parts)
	if err != nil {
		return nil, fmt.Errorf("encoding a span: %w", err)
	}
	return data, nil
}

// PagePopup is a box over the others.
type PagePopup struct {
	PageBox
	// Under is the row of the last column's box the popup belongs to, or -1
	// for the middle of the screen.
	Under int `json:"under"`
	W     int `json:"w"`
}

type PageNote struct {
	Level string `json:"level"`
	Text  string `json:"text"`
	Why   string `json:"why,omitempty"`
}

// PageFoot is the bar under the boxes: the focused box and its keys.
type PageFoot struct {
	Name    string      `json:"name"`
	Keys    [][2]string `json:"keys"`
	Pending string      `json:"pending,omitempty"`
	Global  [][2]string `json:"global"`
}

// PageMouse is what the mouse did on a page: over a tab of the header, or
// over a cell of a box's row. Box counts the boxes from the first column's
// top; -1 is the popup.
type PageMouse struct {
	Tab  *int   `json:"tab"`
	Did  string `json:"did"`
	Box  int    `json:"box"`
	Row  int    `json:"row"`
	Cell int    `json:"cell"`
}

// What the mouse can do, in PageMouse.Did.
const (
	pagePress = "press"
	pageDrag  = "drag"
	pageUp    = "up"
	pageDown  = "down"
	pageNotes = "notes"
)

// pageDrawing collects the boxes a screen draws while a page asks for them.
type pageDrawing struct {
	boxes     []PageBox
	width     []int
	treeSteps []PageTreeStep
}

type pageKind int

const (
	kindPlain pageKind = iota
	kindHead
	kindRule
	kindInline
	kindInlineAI
	kindInlineYou
)

var pageKindNames = map[pageKind]string{
	kindHead: "head", kindRule: "rule", kindInline: "inline", kindInlineAI: "inline ai", kindInlineYou: "inline you",
}

// Rows carry their kind, and where their right half starts, the way they
// carry their target: as sequences that take no cells.
const (
	kindEnd   = ";7412z"
	otherHalf = "\x1b[7413z"
	treeEnd   = ";7414z"
)

func (a *App) markTreeStep(step PageTreeStep, line string) string {
	if a.drawing == nil {
		return line
	}
	a.drawing.treeSteps = append(a.drawing.treeSteps, step)
	return markStart + strconv.Itoa(len(a.drawing.treeSteps)-1) + treeEnd + line
}

func (k pageKind) row(line string) string {
	return markStart + strconv.Itoa(int(k)) + kindEnd + line
}

var toneNames = map[tone]string{
	toneNeutral: "neutral", toneStructure: "structure", toneAttention: "attention", toneAI: "ai", toneContext: "context",
}

// pageRender is render for a page: it keeps the box, and returns as many
// lines as a terminal's box has, for callers that mark them.
func (a *App) pageRender(b box, w int, state boxState) []string {
	out := PageBox{
		Title: b.title, Tag: b.tag, Tone: toneNames[b.tone], Focused: state == boxFocused, Keys: b.keys, Selected: -1, Height: len(b.rows),
		Rows: make([]PageRow, len(b.rows)), hits: make([][]hit, len(b.rows)),
	}
	for i, line := range b.rows {
		out.Rows[i], out.hits[i] = a.pageRow(line)
	}
	for n := len(out.Rows); n > 0 && out.Rows[n-1].blank(); n-- {
		out.Rows = out.Rows[:n-1]
	}
	a.drawing.boxes = append(a.drawing.boxes, out)
	a.drawing.width = append(a.drawing.width, w)
	return make([]string, len(b.rows)+2)
}

func (r PageRow) blank() bool {
	return r.Kind == "" && r.Back == "" && len(r.Spans) == 0 && len(r.Other) == 0
}

// pageInline draws a comment, a thread or a finding under its line: in one
// row when it is short.
func (a *App) pageInline(b box, w int, focused bool) []string {
	s := a.styles
	kind := kindInline
	switch b.tone {
	case toneAI:
		kind = kindInlineAI
	case toneAttention:
		kind = kindInlineYou
	case toneNeutral, toneStructure, toneContext:
	}
	keyStyle := s.muted
	if focused {
		keyStyle = s.accentBold
	}
	var keys []string
	for _, k := range b.keys {
		keys = append(keys, keyStyle.Render(k[0])+s.muted.Render(" "+k[1]))
	}
	title := s.body.Foreground(s.toneColor(b.tone)).Bold(true).Render(b.title)
	if b.tag != "" {
		title += s.muted.Render(" " + b.tag)
	}
	edge := s.muted.Render("  ") + strings.Join(keys, s.muted.Render("  "))
	if len(b.rows) == 1 {
		one := title + s.body.Render("  ") + b.rows[0] + edge
		if lipgloss.Width(one) <= w {
			return []string{kind.row(one)}
		}
	}
	out := []string{kind.row(title + edge)}
	for _, l := range b.rows {
		out = append(out, kind.row(l))
	}
	return out
}

// pageRow turns a drawn line into a page's row, and says what is under each
// cell of it.
func (a *App) pageRow(line string) (PageRow, []hit) {
	line, hits := a.pointer.unmark(line)
	var row PageRow
	if before, after, ok := strings.Cut(line, treeEnd); ok {
		if at := strings.LastIndex(before, markStart); at >= 0 {
			if idx, err := strconv.Atoi(before[at+len(markStart):]); err == nil && a.drawing != nil && idx >= 0 && idx < len(a.drawing.treeSteps) {
				step := a.drawing.treeSteps[idx]
				row.Tree = &step
			}
			line = before[:at] + after
		}
	}
	if before, after, ok := strings.Cut(line, kindEnd); ok {
		if at := strings.LastIndex(before, markStart); at >= 0 {
			if k, err := strconv.Atoi(before[at+len(markStart):]); err == nil {
				row.Kind = pageKindNames[pageKind(k)]
			}
			line = before[:at] + after
		}
	}
	left, right, two := strings.Cut(line, otherHalf)
	row.Spans, row.Back = pageSpans(left)
	if two {
		row.Other, row.OtherBack = pageSpans(right)
	}
	return row, hits
}

// pageSpans splits a drawn line into its styles. A background every cell
// shares is the line's own; blank cells at the end go.
func pageSpans(line string) ([]PageSpan, string) {
	spans := []PageSpan{}
	var st pageStyle
	for len(line) > 0 {
		seq, width, n, _ := ansi.DecodeSequence(line, ansi.NormalState, nil)
		line = line[n:]
		if width == 0 {
			st.apply(seq)
			continue
		}
		class := st.class()
		if strings.HasPrefix(seq, placeholder) {
			last := len(spans) - 1
			if row := placeholderRow(seq); row >= 0 {
				spans = append(spans, PageSpan{Class: class, Cells: width, Picture: &PageSlice{ID: st.picture, Row: row}})
			} else if last >= 0 && spans[last].Picture != nil {
				spans[last].Cells += width
			}
			continue
		}
		if !monospaced(seq) {
			spans = append(spans, PageSpan{Text: seq, Class: class, Cells: width})
			continue
		}
		if last := len(spans) - 1; last >= 0 && spans[last].Cells == 0 && spans[last].Class == class {
			spans[last].Text += seq
			continue
		}
		spans = append(spans, PageSpan{Text: seq, Class: class})
	}
	back := ""
	if len(spans) > 0 {
		back = backOf(spans[0].Class)
	}
	if back != "" && slices.ContainsFunc(spans, func(s PageSpan) bool { return backOf(s.Class) != back }) &&
		backOf(spans[len(spans)-1].Class) != back {
		back = ""
	}
	if back != "" {
		for i, s := range spans {
			if backOf(s.Class) == back {
				spans[i].Class = strings.Join(slices.DeleteFunc(strings.Fields(s.Class), func(c string) bool { return c == backPrefix+back }), " ")
			}
		}
	}
	for last := len(spans) - 1; last >= 0 && spans[last].Picture == nil && backOf(spans[last].Class) == "" && !strings.Contains(spans[last].Class, "invert"); last-- {
		spans[last].Text = strings.TrimRight(spans[last].Text, " ")
		if spans[last].Text != "" {
			break
		}
		spans = spans[:last]
	}
	return spans, back
}

const backPrefix = "b-"

func backOf(class string) string {
	for _, c := range strings.Fields(class) {
		if name, ok := strings.CutPrefix(c, backPrefix); ok {
			return name
		}
	}
	return ""
}

// monospaced reports whether text is a character every monospaced font draws
// one cell wide: ASCII, and the lines and blocks boxes are made of.
func monospaced(text string) bool {
	r, size := utf8.DecodeRuneInString(text)
	return size == len(text) && (r < utf8.RuneSelf || r >= 0x2500 && r <= 0x259f)
}

// pageStyle is the style the SGR sequences so far leave on.
type pageStyle struct {
	fore, back                              string
	bold, italic, underline, invert, struck bool
	// picture is the image the placeholders that follow show.
	picture uint32
}

func (st *pageStyle) apply(seq string) {
	params, ok := strings.CutPrefix(seq, "\x1b[")
	if !ok {
		return
	}
	if id, ok := imageNamed(seq); ok {
		st.picture = id
		return
	}
	if params, ok = strings.CutSuffix(params, "m"); !ok {
		return
	}
	parts := strings.Split(params, ";")
	for i := 0; i < len(parts); i++ {
		switch parts[i] {
		case "", "0":
			*st = pageStyle{}
		case "1":
			st.bold = true
		case "3":
			st.italic = true
		case "4":
			st.underline = true
		case "7":
			st.invert = true
		case "9":
			st.struck = true
		case "22":
			st.bold = false
		case "23":
			st.italic = false
		case "24":
			st.underline = false
		case "27":
			st.invert = false
		case "29":
			st.struck = false
		case "39":
			st.fore = ""
		case "49":
			st.back = ""
		case "38", "48":
			if i+2 >= len(parts) || parts[i+1] != "5" {
				return
			}
			name := pageColors[parts[i+2]]
			if parts[i] == "38" {
				st.fore = name
			} else {
				st.back = name
			}
			i += 2
		}
	}
}

func (st *pageStyle) class() string {
	var out []string
	if st.fore != "" && st.fore != "text" {
		out = append(out, st.fore)
	}
	if st.back != "" && st.back != "bg" {
		out = append(out, backPrefix+st.back)
	}
	for _, f := range []struct {
		on   bool
		name string
	}{{st.bold, "bold"}, {st.italic, "italic"}, {st.underline, "under"}, {st.invert, "invert"}, {st.struck, "struck"}} {
		if f.on {
			out = append(out, f.name)
		}
	}
	return strings.Join(out, " ")
}

// Page draws the screen as a page's boxes.
func (a *App) Page() Page {
	height := max(a.height-2, 0)
	a.pointer.marks = a.pointer.marks[:0]
	page := Page{Columns: a.pageColumns(height), Notes: a.pageNotes(), Foot: a.pageFoot(), Head: a.pageHead(), Suggestions: a.pageSuggestions()}
	page.Popup = a.pagePopup(page.Columns, height)
	a.pageHits(page)
	page.Pictures = a.pagePictures(page)
	return page
}

func (a *App) pageHits(page Page) {
	a.pageBoxes = nil
	for _, c := range page.Columns {
		a.pageBoxes = append(a.pageBoxes, c.Boxes...)
	}
	a.pagePop = nil
	if page.Popup != nil {
		a.pagePop = &page.Popup.PageBox
	}
}

// capture runs draw and returns the boxes it drew and their widths.
func (a *App) capture(draw func()) pageDrawing {
	a.drawing = &pageDrawing{}
	draw()
	d := *a.drawing
	a.drawing = nil
	return d
}

func (a *App) pageColumns(height int) []PageColumn {
	var after []string
	if r := a.review; a.screen == screenReview && r != nil && r.target.Discussion == nil && r.opened != nil {
		return r.pageReview(a, height)
	}
	d := a.capture(func() {
		if a.screen == screenInbox && a.opts.Store != nil {
			a.inboxPage(height)
			return
		}
		a.screenLines(height)
	})
	if len(d.boxes) == 0 {
		return nil
	}
	names := map[screen][]string{
		screenInbox: {"inbox", "repositories", "pull requests", "details"}, screenSettings: {"categories", "settings"},
	}[a.screen]
	for i := range d.boxes {
		if i < len(names) {
			d.boxes[i].Name = names[i]
		}
	}
	switch {
	case a.screen == screenInbox && len(d.boxes) == len(names):
		return []PageColumn{{W: d.width[0], Boxes: d.boxes[:2]}, {W: d.width[2], Boxes: d.boxes[2:]}}
	case a.screen == screenReview:
		if r := a.review; r != nil && r.disc != nil {
			r.nameDiscussion(d.boxes)
		}
	}
	columns := make([]PageColumn, len(d.boxes))
	for i, b := range d.boxes {
		columns[i] = PageColumn{W: d.width[i], Boxes: []PageBox{b}}
	}
	if last := len(d.width) - 1; a.screen == screenSettings {
		after = a.settingsFooter(d.width[last])
	}
	if len(after) > 0 {
		foot := PageBox{Name: "choices", Tone: toneNames[toneNeutral], Selected: -1, Height: len(after)}
		for _, l := range after {
			row, hits := a.pageRow(l)
			foot.Rows, foot.hits = append(foot.Rows, row), append(foot.hits, hits)
		}
		last := &columns[len(columns)-1]
		last.Boxes = append(last.Boxes, foot)
	}
	return columns
}

func (r *review) nameDiscussion(boxes []PageBox) {
	names := []string{onDiscussion, onBody, onTalk}
	if r.dv.railHidden {
		names = names[1:]
	}
	for i := range boxes {
		if i < len(names) {
			boxes[i].Name = names[i]
		}
	}
	if _, ok := r.shownThread(); ok && !r.dv.railHidden && len(boxes) == 2 && r.discItems()[r.dv.cursor].kind == discThread && r.focusOf() != discFocusBody {
		boxes[1].Name = onTalk
	}
}

// railShare is the most a narrow page's rail takes over the diff: as much as
// it has to show, for the call tree is always in view.
const railShare = 2

const railRowsMax = 1000

func (r *review) pageReview(a *App, height int) []PageColumn {
	panes := r.workbenchPanes(a)
	focus, _ := a.focusOf("workbench", panes)
	lineFocused := focus.name == "this line"
	railState, rightState := boxDimmed, boxFocused
	if focus.name == "review" {
		railState, rightState = boxFocused, boxDimmed
	}
	topRail := a.opts.Config.Review.RailPosition == config.RailTop
	narrow := a.width < narrowBelow || topRail
	sideW, rightW, railH, rightH := a.reviewSidebar(a.width), a.width, height, height
	switch {
	case r.wb.railHidden:
		sideW = 0
	case topRail:
		sideW = a.width
		whole := a.capture(func() { r.renderRailBox(a, sideW, railRowsMax, railState) })
		railH = max(min(len(whole.boxes[0].Rows)+2, max(height/3, 8)), 6)
		rightH = max(height-railH, 6)
	case narrow:
		sideW = a.width
		whole := a.capture(func() { r.renderRailBox(a, sideW, railRowsMax, railState) })
		railH = max(min(len(whole.boxes[0].Rows)+2, height/railShare), 6)
		rightH = height - railH
	default:
		rightW = max(a.width-sideW-1, 8)
	}
	a.bodyRows = max(rightH-2, 1)
	d := a.capture(func() {
		if !r.wb.railHidden {
			r.renderRailBox(a, sideW, railH, railState)
		}
		r.renderRightBox(a, rightW, rightH, rightState, lineFocused)
	})
	last := len(d.boxes) - 1
	if last < 0 {
		return nil
	}
	d.boxes[0].Name = "review"
	if !r.wb.railHidden {
		fillRows(d.boxes[0].Rows)
	}
	d.boxes[last].Name = r.rightName()
	if r.showsDiff() {
		d.boxes[last].Selected = r.selectedRow(d.boxes[last].hits)
	}
	if narrow || last == 0 {
		return []PageColumn{{W: a.width, Boxes: d.boxes}}
	}
	return []PageColumn{{W: sideW, Boxes: d.boxes[:1]}, {W: rightW, Boxes: d.boxes[1:]}}
}

// fillRows gives a row whose name is marked that background from edge to edge.
func fillRows(rows []PageRow) {
	for i := range rows {
		for _, s := range rows[i].Spans {
			if back := backOf(s.Class); back != "" && rows[i].Back == "" {
				rows[i].Back = back
			}
		}
	}
}

// selectedRow is the drawn row of the last selected line, or -1 without a
// selection.
func (r *review) selectedRow(hits [][]hit) int {
	if r.pv.visual < 0 {
		return -1
	}
	_, to := r.pv.selection()
	return rowOfLine(hits, to)
}

func rowOfLine(hits [][]hit, line int) int {
	return slices.IndexFunc(hits, func(row []hit) bool {
		return slices.ContainsFunc(row, func(h hit) bool { return h.pane == "diff" && h.row == line && !h.inline })
	})
}

func (a *App) pagePopup(columns []PageColumn, height int) *PagePopup {
	r := a.review
	under := -1
	d := a.capture(func() {
		switch {
		case a.messages != nil:
			a.messagesOverlay(nil, height)
		case a.help != nil:
			a.helpOverlay(nil, height)
		case a.screen == screenReview && r != nil && r.popup != nil:
			r.popupView(a, a.width, height)
			if len(columns) > 0 && r.popup.kind != popupText && r.popup.kind != popupFind && r.target.Discussion == nil && r.showsDiff() {
				boxes := columns[len(columns)-1].Boxes
				under = rowOfLine(boxes[len(boxes)-1].hits, r.pv.cursor)
			}
		case a.screen == screenInbox && a.inboxSearch != nil:
			(&review{popup: a.inboxSearch}).popupView(a, a.width, height)
		}
	})
	if len(d.boxes) == 0 {
		return nil
	}
	b := d.boxes[0]
	b.Focused = true
	if b.Name == "" {
		b.Name = onFinder
	}
	if a.messages != nil {
		b.Name = onMessages
	}
	return &PagePopup{PageBox: b, Under: under, W: d.width[0]}
}

func (a *App) pageNotes() []PageNote {
	names := map[level]string{levelDone: "done", levelWarning: "warning", levelError: "error"}
	out := []PageNote{}
	for _, m := range slices.Backward(a.errors) {
		out = append(out, PageNote{Level: names[m.level], Text: m.text, Why: m.why})
	}
	if a.notice.text != "" {
		out = append(out, PageNote{Level: names[a.notice.level], Text: a.notice.text, Why: a.notice.why})
	}
	return out
}

func (a *App) pageFoot() PageFoot {
	p := a.focusedPane()
	if t := a.textBox(); t != nil {
		p = pane{name: strings.TrimSpace(t.Mode().String() + "  " + t.Pending()), keys: t.modeKeys()}
	}
	if p.keys == nil {
		p.keys = [][2]string{}
	}
	return PageFoot{Name: p.name, Keys: p.keys, Pending: a.keys.pending(), Global: a.everywhereKeys().edge()}
}

func (a *App) pageHead() PageHead {
	head := PageHead{Meta: []string{}, Theme: a.themeName(), Palette: a.pagePalette()}
	for i, sc := range screens {
		head.Tabs = append(head.Tabs, sc.name())
		if sc == a.screen {
			head.Tab = i
		}
	}
	r := a.review
	if a.screen == screenInbox && a.opts.Store != nil {
		head.Title, head.Meta = "Reviews", append(a.crumbs(), a.lastPoll())
		return head
	}
	if a.screen != screenReview || r == nil || r.target.Discussion != nil || r.opened == nil {
		if crumbs := a.crumbs(); len(crumbs) > 0 {
			head.Title, head.Meta = crumbs[0], crumbs[1:]
		}
		return head
	}
	head.Title, head.Busy = r.label(), r.aiStatus(a)
	switch {
	case r.pull != nil:
		head.Meta, head.Checks = append(head.Meta, r.pull.Author), strings.ToLower(r.pull.Checks)
	case r.stored != nil:
		head.Meta, head.Checks = append(head.Meta, r.stored.Author), strings.ToLower(r.stored.Checks)
	}
	if r.reopened != "" {
		head.Meta = append(head.Meta, r.reopened)
	}
	if seen, total := r.seenCount(); total > 0 {
		head.Meta = append(head.Meta, fmt.Sprintf("%d of %d seen", seen, total))
	}
	pos := string(a.opts.Config.Review.RailPosition)
	if pos == "" {
		pos = string(config.RailSidebar)
	}
	head.RailPosition = pos
	head.Send = true
	return head
}

// pagePalette returns the hex colours of the active theme for a web page, or
// nil when the theme uses the host's own semantic colours ("terminal").
func (a *App) pagePalette() map[string]string {
	t := a.opts.Theme
	if t.name == "" || t.name == "terminal" || t.name == pageThemeName {
		return nil
	}
	raw, err := json.Marshal(t.palette)
	if err != nil {
		return nil
	}
	var colors map[string]string
	if err := json.Unmarshal(raw, &colors); err != nil {
		return nil
	}
	for k, v := range colors {
		if !hexColor.MatchString(v) {
			delete(colors, k)
		}
	}
	if len(colors) == 0 {
		return nil
	}
	return colors
}

// pageMouse answers the mouse as mouse does, with the page's boxes in place
// of the screen's cells.
func (a *App) pageMouse(m PageMouse) tea.Cmd {
	switch {
	case m.Did == pageNotes:
		a.settle()
		a.openMessages()
		return nil
	case m.Tab != nil:
		if *m.Tab < 0 || *m.Tab >= len(screens) || a.typing() {
			return nil
		}
		a.settle()
		a.switchScreen(screens[*m.Tab])
		return a.entered()
	}
	t, off, ok := a.underPage(m)
	switch m.Did {
	case pagePress:
		return a.pressed(t, off, ok)
	case pageDrag:
		if ok {
			return a.drag(t)
		}
	case pageUp, pageDown:
		by := 1
		if m.Did == pageUp {
			by = -1
		}
		a.settle()
		return a.wheel(t, by)
	}
	return nil
}

func (a *App) underPage(m PageMouse) (target, int, bool) {
	var b PageBox
	switch {
	case m.Box < 0 && a.pagePop != nil:
		b = *a.pagePop
	case m.Box < 0 || m.Box >= len(a.pageBoxes) || a.pagePop != nil:
		return target{}, 0, false
	default:
		b = a.pageBoxes[m.Box]
	}
	if m.Row >= 0 && m.Row < len(b.hits) {
		for _, h := range slices.Backward(b.hits[m.Row]) {
			if h.x <= m.Cell {
				return h.target, m.Cell - h.x, true
			}
		}
	}
	return target{pane: b.Name, row: -1}, 0, true
}
