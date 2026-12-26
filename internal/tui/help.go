package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// help is the keys overlay: how far it is scrolled, and the filter being
// typed or kept.
type help struct {
	top    int
	filter *textBox
	text   string
}

var helpKeys = [][2]string{{"j k", "scroll"}, {"/", "filter"}, {"esc", "close"}}

// helpSection is one titled group of the overlay's keys.
type helpSection struct {
	name string
	keys keymap
}

// helpSections are the keys of what's on screen: the focused box's first,
// then the screen's other boxes, then the keys that work everywhere.
func (a *App) helpSections() (string, []helpSection) {
	var focused string
	var all []helpSection
	add := func(name string, keys keymap) {
		all = append(all, helpSection{name, keys})
	}
	switch a.screen {
	case screenInbox:
		add("inbox", a.inboxKeys())
	case screenSettings:
		add("settings", settingsMap)
	case screenReview:
		if r := a.review; r != nil && r.target.Discussion != nil {
			add("discussion", discussionMap)
		}
		if r := a.review; r != nil && r.opened != nil {
			add("diff", diffMap)
			add("this line", lineMap)
			add("review rail", railMap)
			add("threads", threadsMap)
			add("commits", commitsMap)
			add("send", sendMap)
			add("ai", aiMap)
			switch p := a.focusedPane().name; p {
			case "review":
				focused = "review rail"
			case "diff", "this line", "threads", "commits", "send", "ai":
				focused = p
			}
		}
	case screenUnset:
	}
	if focused == "" && len(all) > 0 {
		focused = all[0].name
	}
	for i, sec := range all {
		if sec.name == focused {
			all = append(append([]helpSection{sec}, all[:i]...), all[i+1:]...)
			break
		}
	}
	return focused, append(all, helpSection{"everywhere", a.everywhereKeys()}, helpSection{"typing", typingKeys})
}

// helpRows are the overlay's rows, w cells wide, with the filter applied.
func (a *App) helpRows(w int) []string {
	s := a.styles
	_, sections := a.helpSections()
	text := strings.ToLower(a.help.text)
	if a.help.filter != nil {
		text = strings.ToLower(a.help.filter.Value())
	}
	keyW := 0
	for _, sec := range sections {
		for _, b := range sec.keys {
			keyW = max(keyW, lipgloss.Width(b.label))
		}
	}
	var rows []string
	for _, sec := range sections {
		var keys []string
		for _, b := range sec.keys {
			if text != "" && !strings.Contains(strings.ToLower(b.label+" "+b.long), text) {
				continue
			}
			keys = append(keys, s.body.Render(" "+cell(b.label, keyW+2, false))+s.muted.Render(clip(b.long, max(w-keyW-3, 1))))
		}
		if len(keys) == 0 {
			continue
		}
		if len(rows) > 0 {
			rows = append(rows, "")
		}
		rows = append(rows, s.accentBold.Render(sec.name))
		rows = append(rows, keys...)
	}
	if len(rows) == 0 {
		rows = []string{s.muted.Render("no keys match " + text)}
	}
	return rows
}

// helpOverlay draws the keys box centred over lines, the screen.
func (a *App) helpOverlay(lines []string, height int) []string {
	w := min(a.width-4, proseMax)
	focused, _ := a.helpSections()
	title := "keys"
	if focused != "" {
		title += " · " + focused
	}
	room := max(min(height-4, 30), 3)
	rows := a.helpRows(w - 4)
	if a.help.filter != nil {
		rows = append([]string{"/" + a.help.filter.line(a.styles, w-5)}, rows...)
	}
	a.help.top = min(a.help.top, max(len(rows)-room, 0))
	keys := helpKeys
	if a.help.filter != nil {
		keys = append([][2]string{{"⏎", "keep"}}, a.help.filter.keys("clear")...)
	}
	b := a.render(box{title: title, tone: toneContext, rows: slicePreview(rows, a.help.top, room), keys: keys}, w, boxFocused)
	return place(lines, b, w, height, a.width)
}

// place draws box, w cells wide, centred over lines, which stay drawn around
// it.
func place(lines, box []string, w, height, width int) []string {
	return placeAt(lines, box, w, height, width, max((height-len(box))/2, 0), max((width-w)/2, 0))
}

// placeAt is place with the box's top left cell given.
func placeAt(lines, box []string, w, height, width, top, left int) []string {
	out := make([]string, height)
	copy(out, lines)
	for i, row := range box {
		at := top + i
		if at >= height {
			break
		}
		under := out[at]
		pad := max(left-ansi.StringWidth(under), 0)
		out[at] = ansi.Truncate(under, left, "") + strings.Repeat(" ", pad) + row + ansi.Cut(under, left+w, width)
	}
	return out
}

// helpKey answers a key while the overlay is open.
func (a *App) helpKey(msg tea.KeyMsg) {
	h := a.help
	if h.filter != nil {
		if msg.String() == "enter" {
			h.text, h.filter = h.filter.Value(), nil
			return
		}
		switch h.filter.key(a, msg) {
		case textClosed:
			h.filter, h.text = nil, ""
		case textUsed:
			h.top = 0
		case textLeft:
		}
		return
	}
	switch msg.String() {
	case "?", "q", "esc":
		a.help = nil
	case "j", "down":
		h.top++
	case "k", "up":
		h.top = max(h.top-1, 0)
	case "ctrl+d":
		h.top += 10
	case "ctrl+u":
		h.top = max(h.top-10, 0)
	case "/":
		h.filter = newTextLine(h.text)
	}
}
