package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/store"
)

type rowKind int

const (
	rowUnset rowKind = iota
	rowHost
	rowSignIn
	rowPoll
	rowHostAI
	rowRepo
	rowAddRepo
	rowAddHost
	rowTheme
	rowGraph
	rowEditor
	rowAgent
	rowAIModel
	rowAIThinking
	rowInstructions
	rowLayout
	rowRailPosition
	rowFold
	rowSeen
	rowTint
	rowMarkdown
	rowHints
	rowCommentKind
	rowIgnore
)

type settingRow struct {
	kind rowKind
	host int
	repo int
}

type categoryKind int

const (
	categoryHost categoryKind = iota
	categoryAddHost
	categoryAppearance
	categoryReview
	categoryAI
)

// category is one line of the settings sidebar: a host, adding one, or a
// group of the app's own settings.
type category struct {
	kind categoryKind
	host int
}

func (c category) name(cfg config.Config) string {
	switch c.kind {
	case categoryHost:
		if c.host < len(cfg.Hosts) {
			return cfg.Hosts[c.host].Name
		}
	case categoryAddHost:
		return "+ add a host"
	case categoryAppearance:
		return "appearance"
	case categoryReview:
		return "review"
	case categoryAI:
		return "ai"
	}
	return ""
}

// settings is the settings screen: categories on the left, and the
// selected one's settings on the right, each a value ⏎ changes.
type settings struct {
	category int
	themes   []string
	// cursor is the row in each category's settings, by its name, so moving
	// between categories keeps where each was.
	cursor map[string]int
	polls  map[string]store.Poll
	// input is open while a host, a repository or the ignore patterns are
	// typed; done takes what was typed.
	input *textBox
	label string
	done  func(a *App, text string) tea.Cmd
	// area is open while the AI's instructions are written.
	area *textBox
}

type pollsMsg struct {
	polls []store.Poll
	err   error
}

func (a *App) loadPolls() tea.Cmd {
	if a.opts.Store == nil {
		return nil
	}
	return a.do(func(ctx context.Context) tea.Msg {
		polls, err := a.opts.Store.Polls(ctx)
		return pollsMsg{polls: polls, err: err}
	})
}

var (
	pollChoices     = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 30 * time.Minute}
	graphChoices    = []int{15, 30, 60, 120}
	editorChoices   = []int{60, 70, 80, 90, 100}
	agentChoices    = []config.Agent{config.AgentNone, config.AgentClaude, config.AgentPi}
	thinkingChoices = []config.Thinking{
		config.ThinkingDefault, config.ThinkingOff, config.ThinkingMinimal,
		config.ThinkingLow, config.ThinkingMedium, config.ThinkingHigh,
		config.ThinkingXHigh, config.ThinkingMax,
	}
	notifyChoices = [][]config.Notify{nil, {config.NotifyRequests, config.NotifyReplies}, {config.NotifyReplies}, {config.NotifyRequests}}
)

func (a *App) categories() []category {
	var out []category
	for i := range a.opts.Config.Hosts {
		out = append(out, category{kind: categoryHost, host: i})
	}
	out = append(out, category{kind: categoryAddHost}, category{kind: categoryAppearance}, category{kind: categoryReview})
	if a.opts.Shared {
		return out
	}
	return append(out, category{kind: categoryAI})
}

// categoryNumber is the digit that opens category i, from 1, or 0 for
// "+ add a host", which a digit doesn't open.
func (a *App) categoryNumber(i int) int {
	n := 0
	for j, c := range a.categories() {
		if c.kind != categoryAddHost {
			n++
		}
		if j == i {
			if c.kind == categoryAddHost {
				return 0
			}
			return n
		}
	}
	return 0
}

// pickCategory opens the category with digit n, giving its settings the
// focus.
func (a *App) pickCategory(n int) {
	for i := range a.categories() {
		if a.categoryNumber(i) == n {
			a.settings.category = i
			a.setFocus("settings", settingsPanes, "settings")
			return
		}
	}
}

// stepCategory goes to the next or previous numbered category, wrapping
// around.
func (a *App) stepCategory(by int) {
	last := 0
	for i := range a.categories() {
		last = max(last, a.categoryNumber(i))
	}
	cur := a.categoryNumber(a.settings.category)
	if cur == 0 {
		cur = a.categoryNumber(a.settings.category - 1)
	}
	next := (cur-1+by+last)%last + 1
	for i := range a.categories() {
		if a.categoryNumber(i) == next {
			a.settings.category = i
			return
		}
	}
}

func (a *App) currentCategory() category {
	cats := a.categories()
	a.settings.category = min(max(a.settings.category, 0), len(cats)-1)
	return cats[a.settings.category]
}

// settingRows are the selected category's rows.
func (a *App) settingRows() []settingRow {
	c := a.currentCategory()
	switch c.kind {
	case categoryHost:
		rows := []settingRow{{kind: rowSignIn, host: c.host}, {kind: rowPoll, host: c.host}, {kind: rowHostAI, host: c.host}}
		if a.opts.Shared {
			rows = []settingRow{{kind: rowPoll, host: c.host}}
			if a.hasChat() {
				rows = append(rows, settingRow{kind: rowHostAI, host: c.host})
			}
		}
		if c.host < len(a.opts.Config.Hosts) {
			for j := range a.opts.Config.Hosts[c.host].Repos {
				rows = append(rows, settingRow{kind: rowRepo, host: c.host, repo: j})
			}
		}
		return append(rows, settingRow{kind: rowAddRepo, host: c.host})
	case categoryAddHost:
		return []settingRow{{kind: rowAddHost}}
	case categoryAppearance:
		if a.opts.Page || a.opts.Shared {
			return []settingRow{{kind: rowTheme}, {kind: rowGraph}}
		}
		return []settingRow{{kind: rowTheme}, {kind: rowGraph}, {kind: rowEditor}}
	case categoryReview:
		if a.opts.Page {
			return []settingRow{{kind: rowLayout}, {kind: rowRailPosition}, {kind: rowFold}, {kind: rowSeen}, {kind: rowTint}, {kind: rowMarkdown}, {kind: rowHints}, {kind: rowCommentKind}, {kind: rowIgnore}}
		}
		return []settingRow{{kind: rowLayout}, {kind: rowFold}, {kind: rowSeen}, {kind: rowTint}, {kind: rowMarkdown}, {kind: rowHints}, {kind: rowCommentKind}, {kind: rowIgnore}}
	case categoryAI:
		return []settingRow{{kind: rowAgent}, {kind: rowAIModel}, {kind: rowAIThinking}, {kind: rowInstructions}}
	}
	return nil
}

func (a *App) rowCursor() int {
	rows := a.settingRows()
	key := a.currentCategory().name(a.opts.Config)
	at := min(max(a.settings.cursor[key], 0), max(len(rows)-1, 0))
	return at
}

func (a *App) setRowCursor(at int) {
	if a.settings.cursor == nil {
		a.settings.cursor = map[string]int{}
	}
	a.settings.cursor[a.currentCategory().name(a.opts.Config)] = at
}

// settingsPanes are the settings screen's boxes: the selected category's
// settings first, so they have the focus when the screen opens.
var settingsPanes = []pane{
	{name: "settings", row: 0, col: 1, keys: [][2]string{{"⏎", "change"}, {"a", "add"}, {"d", "remove"}}},
	{name: "categories", row: 0, col: 0, keys: [][2]string{{"j k", "category"}, {"⏎", "open"}}},
}

func (a *App) settingsKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	st := &a.settings
	if st.area != nil {
		return a.instructionsKey(msg), true
	}
	if st.input != nil {
		if msg.String() == "enter" {
			text := strings.TrimSpace(st.input.Value())
			done := st.done
			st.input = nil
			if text != "" || st.label == "ignore" {
				return done(a, text), true
			}
			return nil, true
		}
		if st.input.key(a, msg) == textClosed {
			st.input = nil
		}
		return nil, true
	}
	cmd, _, ok := a.keys.feed(msg.String(), settingsMap.commands(), false)
	if !ok {
		return nil, true
	}
	if cmd == "" {
		return nil, false
	}
	switch cmd {
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		a.pickCategory(int(cmd[0] - '0'))
		return nil, true
	case "[", "]":
		a.stepCategory(map[string]int{"[": -1, "]": 1}[cmd])
		return nil, true
	}
	focus, _ := a.focusOf("settings", settingsPanes)
	if focus.name == "categories" {
		n := len(a.categories())
		switch cmd {
		case "j", "down":
			st.category = min(st.category+1, n-1)
		case "k", "up":
			st.category = max(st.category-1, 0)
		case "gg":
			st.category = 0
		case "G":
			st.category = n - 1
		case "enter", " ", "l", "right":
			if c := a.currentCategory(); c.kind == categoryAddHost {
				return a.changeSetting(settingRow{kind: rowAddHost}, "enter"), true
			}
			a.setFocus("settings", settingsPanes, "settings")
		case "a":
			if c := a.currentCategory(); c.kind == categoryHost {
				return a.askRepo(c.host), true
			}
			return a.changeSetting(settingRow{kind: rowAddHost}, "a"), true
		case "d":
			if c := a.currentCategory(); c.kind == categoryHost {
				return a.changeSetting(settingRow{kind: rowHost, host: c.host}, "d"), true
			}
		}
		return nil, true
	}
	rows := a.settingRows()
	at := a.rowCursor()
	switch cmd {
	case "j", "down":
		a.setRowCursor(min(at+1, len(rows)-1))
		return nil, true
	case "k", "up":
		a.setRowCursor(max(at-1, 0))
		return nil, true
	case "gg":
		a.setRowCursor(0)
		return nil, true
	case "G":
		a.setRowCursor(len(rows) - 1)
		return nil, true
	case "h", "left":
		a.setFocus("settings", settingsPanes, "categories")
		return nil, true
	}
	if at >= len(rows) {
		return nil, true
	}
	row := rows[at]
	if cmd == "d" && row.kind != rowRepo {
		if c := a.currentCategory(); c.kind == categoryHost {
			row = settingRow{kind: rowHost, host: c.host}
		}
	}
	if cmd == "a" && row.kind != rowRepo && row.kind != rowAddRepo {
		if c := a.currentCategory(); c.kind == categoryHost {
			return a.askRepo(c.host), true
		}
		row = settingRow{kind: rowAddHost}
	}
	return a.changeSetting(row, cmd), true
}

// changeSetting applies a key to a row, then writes the config.
func (a *App) changeSetting(row settingRow, cmd string) tea.Cmd {
	cfg := a.opts.Config
	cfg.Hosts = slices.Clone(cfg.Hosts)
	var host *config.Host
	if row.host < len(cfg.Hosts) {
		cfg.Hosts[row.host].Repos = slices.Clone(cfg.Hosts[row.host].Repos)
		host = &cfg.Hosts[row.host]
	}
	activate := cmd == "enter" || cmd == " "
	switch row.kind {
	case rowHost:
		switch {
		case cmd == "d" && host != nil:
			cfg.Hosts = slices.Delete(cfg.Hosts, row.host, row.host+1)
		case cmd == "a" && host != nil:
			return a.askRepo(row.host)
		default:
			return nil
		}
	case rowSignIn:
		if !activate || host == nil {
			return nil
		}
		switch host.SignInWith() {
		case config.SignInGH:
			host.SignIn, host.TokenEnv = config.SignInKeychain, ""
		case config.SignInKeychain:
			at := row.host
			return a.ask("environment variable with the token", "", func(a *App, name string) tea.Cmd {
				cfg := a.opts.Config
				cfg.Hosts = slices.Clone(cfg.Hosts)
				if at >= len(cfg.Hosts) {
					return nil
				}
				cfg.Hosts[at].SignIn, cfg.Hosts[at].TokenEnv = config.SignInEnv, name
				return a.saveConfig(cfg)
			})
		case config.SignInEnv:
			host.SignIn, host.TokenEnv = config.SignInGH, ""
		}
	case rowPoll:
		if !activate || host == nil {
			return nil
		}
		host.Poll.Duration = next(pollChoices, host.PollEvery())
	case rowHostAI:
		if !activate || host == nil {
			return nil
		}
		host.AI = !host.AI
	case rowRepo:
		if host == nil || row.repo >= len(host.Repos) {
			return nil
		}
		r := &host.Repos[row.repo]
		switch cmd {
		case "enter", " ", "w":
			if r.WatchWhat() == config.WatchInvolved {
				r.Watch = config.WatchAll
			} else {
				r.Watch = config.WatchInvolved
			}
		case "D":
			r.Drafts = toggled(r.ListsDrafts())
		case "N":
			i := slices.IndexFunc(notifyChoices, func(n []config.Notify) bool { return slices.Equal(n, r.Notify) })
			r.Notify = notifyChoices[(i+1)%len(notifyChoices)]
		case "d":
			host.Repos = slices.Delete(host.Repos, row.repo, row.repo+1)
		case "a":
			return a.askRepo(row.host)
		default:
			return nil
		}
	case rowAddRepo:
		if !activate && cmd != "a" {
			return nil
		}
		return a.askRepo(row.host)
	case rowAddHost:
		if !activate && cmd != "a" {
			return nil
		}
		return a.ask("host", "", func(a *App, name string) tea.Cmd {
			cfg := a.opts.Config
			cfg.Hosts = append(slices.Clone(cfg.Hosts), config.Host{Name: name})
			return a.saveConfig(cfg)
		})
	case rowTheme:
		if !activate {
			return nil
		}
		theme, ok := a.nextTheme()
		if !ok {
			return nil
		}
		cfg.Theme = theme.name
		if a.opts.Page && theme.name == "terminal" {
			a.opts.Theme = pageTheme()
		} else {
			a.opts.Theme = theme
		}
		if !a.opts.Page {
			a.styles = newStyles(theme, a.diagrams)
		}
		a.diagrams.forget()
	case rowGraph:
		if !activate {
			return nil
		}
		cfg.Graph.Limit = next(graphChoices, cfg.GraphLimit())
	case rowEditor:
		if !activate {
			return nil
		}
		cfg.Editor.Size = next(editorChoices, cfg.EditorSize())
	case rowAgent:
		if !activate {
			return nil
		}
		cfg.AI.Agent = next(agentChoices, cfg.AI.Agent)
	case rowAIModel:
		switch {
		case activate:
			return a.ask("model", cfg.AI.Model, func(a *App, text string) tea.Cmd {
				cfg := a.opts.Config
				cfg.AI.Model = strings.TrimSpace(text)
				return a.saveConfig(cfg)
			})
		case cmd == "d":
			cfg.AI.Model = ""
		default:
			return nil
		}
	case rowAIThinking:
		switch {
		case activate:
			cfg.AI.Thinking = next(thinkingChoices, cfg.AI.Thinking)
		case cmd == "d":
			cfg.AI.Thinking = config.ThinkingDefault
		default:
			return nil
		}
	case rowInstructions:
		switch {
		case activate:
			return a.writeInstructions()
		case cmd == "d":
			cfg.AI.Instructions = ""
		default:
			return nil
		}
	case rowLayout:
		if !activate {
			return nil
		}
		cfg.Review.Layout = config.LayoutSideBySide
		if cfg.Review.Layout == a.opts.Config.Review.Layout {
			cfg.Review.Layout = config.LayoutUnified
		}
	case rowRailPosition:
		if !activate {
			return nil
		}
		cfg.Review.RailPosition = config.RailTop
		if cfg.Review.RailPosition == a.opts.Config.Review.RailPosition {
			cfg.Review.RailPosition = config.RailSidebar
		}
	case rowFold:
		if !activate {
			return nil
		}
		cfg.Review.FoldUnchanged = toggled(a.foldUnchanged())
	case rowSeen:
		if !activate {
			return nil
		}
		cfg.Review.SeenOnScroll = toggled(a.seenOnScroll())
	case rowTint:
		if !activate {
			return nil
		}
		cfg.Review.LineTint = toggled(a.lineTint())
	case rowMarkdown:
		if !activate {
			return nil
		}
		cfg.Review.RenderMarkdown = toggled(a.renderMarkdown())
	case rowHints:
		if !activate {
			return nil
		}
		cfg.Review.JumpHints = toggled(a.jumpHints())
	case rowCommentKind:
		if !activate {
			return nil
		}
		cfg.Review.CommentKind = string(next(commentKinds, a.defaultKind()))
	case rowIgnore:
		if !activate {
			return nil
		}
		return a.ask("ignore", strings.Join(cfg.Review.Ignore, ", "), func(a *App, text string) tea.Cmd {
			cfg := a.opts.Config
			cfg.Review.Ignore = nil
			for _, p := range strings.Split(text, ",") {
				if p = strings.TrimSpace(p); p != "" {
					cfg.Review.Ignore = append(cfg.Review.Ignore, p)
				}
			}
			return a.saveConfig(cfg)
		})
	case rowUnset:
		return nil
	}
	return a.saveConfig(cfg)
}

func (a *App) askRepo(host int) tea.Cmd {
	return a.ask("repository owner/name", "", func(a *App, name string) tea.Cmd {
		cfg := a.opts.Config
		cfg.Hosts = slices.Clone(cfg.Hosts)
		if host >= len(cfg.Hosts) {
			return nil
		}
		if strings.Count(name, "/") != 1 {
			a.refuse("add "+name, "a repository is owner/name")
			return nil
		}
		cfg.Hosts[host].Repos = append(slices.Clone(cfg.Hosts[host].Repos), config.Repo{Name: name})
		return a.saveConfig(cfg)
	})
}

func (a *App) ask(label, value string, done func(a *App, text string) tea.Cmd) tea.Cmd {
	a.settings.input, a.settings.label, a.settings.done = newTextLine(value), label, done
	return nil
}

// writeInstructions opens the text area on the AI's instructions, trail's
// own when none are set, so there is something to edit.
func (a *App) writeInstructions() tea.Cmd {
	text := a.opts.Config.AI.Instructions
	if text == "" {
		text = defaultInstructions
	}
	a.settings.area = newText(text)
	a.settings.area.Edit()
	return nil
}

// instructionsKey types into the open text area; ctrl+s keeps the text,
// unless it is trail's own or empty, which both mean the default.
func (a *App) instructionsKey(msg tea.KeyMsg) tea.Cmd {
	st := &a.settings
	if msg.String() == "ctrl+s" {
		text := strings.TrimSpace(st.area.Value())
		st.area = nil
		if text == defaultInstructions {
			text = ""
		}
		cfg := a.opts.Config
		cfg.AI.Instructions = text
		return a.saveConfig(cfg)
	}
	if st.area.key(a, msg) == textClosed {
		st.area = nil
	}
	return nil
}

// saveConfig keeps cfg when it is valid and writes it, where trail watch
// reads it on its next poll.
func (a *App) saveConfig(cfg config.Config) tea.Cmd {
	if a.opts.ConfigPath == "" {
		a.warn("no config file: the change lasts until you quit")
		a.useConfig(cfg)
		return nil
	}
	if err := config.Save(a.opts.ConfigPath, cfg); err != nil {
		a.fail("save the settings", err)
		return nil
	}
	a.useConfig(cfg)
	a.done("saved")
	return nil
}

func (a *App) useConfig(cfg config.Config) {
	a.opts.Config = cfg
	if a.review != nil {
		a.review.graphLimit = cfg.GraphLimit()
	}
	a.resizeEditor()
}

func (a *App) themeName() string {
	if a.opts.Theme.name != "" && a.opts.Theme.name != pageThemeName {
		return a.opts.Theme.name
	}
	if a.opts.Config.Theme != "" {
		return a.opts.Config.Theme
	}
	if a.opts.Page {
		return "terminal"
	}
	return DefaultTheme
}

// nextTheme is the theme after the current one, its file read again. One that
// doesn't load is reported and passed over, so it doesn't block the rest.
func (a *App) nextTheme() (Theme, bool) {
	names, err := listThemes(a.opts.ThemeFiles)
	if err != nil {
		a.fail("list the themes", err)
		return Theme{}, false
	}
	a.settings.themes = names
	name := a.themeName()
	for range names {
		name = next(names, name)
		theme, err := ThemeNamed(name, a.opts.ThemeFiles)
		if err == nil {
			return theme, true
		}
		a.fail("load the theme "+name, err)
	}
	return Theme{}, false
}

// next is the choice after cur, or the first when cur isn't one.
func next[T comparable](choices []T, cur T) T {
	return choices[(slices.Index(choices, cur)+1)%len(choices)]
}

func toggled(was bool) *bool {
	v := !was
	return &v
}

func percent(n int) string { return fmt.Sprintf("%d%%", n) }

func onOff(b bool) string {
	if b {
		return "ON"
	}
	return "OFF"
}

func (a *App) settingsLines(height int) []string {
	s := a.styles
	cfg := a.opts.Config
	st := &a.settings
	cats := a.categories()
	cat := a.currentCategory()
	focus, _ := a.focusOf("settings", settingsPanes)
	state := func(name string) boxState { return a.state("settings", settingsPanes, name) }

	sideW := sidebarWidth(a.width)
	mainW := a.width - sideW - 1
	narrow := a.width < narrowBelow
	if narrow {
		sideW, mainW = a.width, a.width
	}
	// The footer under the boxes: the selected setting's choices, or the
	// text being typed.
	footer := a.settingsFooter(mainW)
	boxH := max(height-len(footer)-1, 6)

	var side []string
	side = append(side, s.muted.Render("hosts"))
	if len(cfg.Hosts) == 0 {
		side = append(side, s.faint.Render("no hosts yet"))
	}
	for i, c := range cats {
		if c.kind == categoryAppearance {
			side = append(side, "", s.muted.Render("general"))
		}
		count := ""
		if c.kind == categoryHost {
			count = fmt.Sprint(len(cfg.Hosts[c.host].Repos))
		}
		num := "  "
		if n := a.categoryNumber(i); n > 0 {
			num = itemNumber(n - 1)
		}
		text := sideRow(i == st.category, num, c.name(cfg), count, sideW-4)
		switch {
		case i == st.category && focus.name == "categories":
			side = append(side, s.cursor.Render(text))
		case i == st.category:
			side = append(side, s.activeRow.Render(text))
		default:
			side = append(side, s.body.Render(text))
		}
		a.mark(target{pane: "categories", row: i}, side[len(side)-1:])
	}
	for len(side) < boxH-2 {
		side = append(side, "")
	}
	sideBox := a.render(box{title: "settings", tone: toneContext, rows: side, keys: settingsPanes[1].keys,
		hint: [][2]string{{"[ ]", "category"}}}, sideW, state("categories"))
	a.mark(target{pane: "categories", row: -1}, sideBox)

	rows := a.settingRows()
	at := a.rowCursor()
	lines, cursorLine := a.settingsTable(rows, at, focus.name == "settings", mainW-4)
	lines = a.scrollList("settings", lines, cursorLine, boxH-2)
	for len(lines) < boxH-2 {
		lines = append(lines, "")
	}
	tag := fmt.Sprintf("%d/%d", at+1, len(rows))
	if cat.kind == categoryHost {
		tag += " · " + a.hostStatus(cfg.Hosts[cat.host].Name)
	}
	mainBox := a.render(box{title: cat.name(cfg), tag: tag, tone: toneStructure, rows: lines, keys: a.settingsBoxKeys(rows, at)}, mainW, state("settings"))
	a.mark(target{pane: "settings", row: -1}, mainBox)

	var out []string
	switch {
	case !narrow:
		out = a.beside(1, sideBox, mainBox)
	case focus.name == "categories":
		out = sideBox
	default:
		out = mainBox
	}
	return append(append(out, ""), footer...)
}

// settingsTable draws a category's rows w cells wide: the settings with
// their labels in one column and values in the next, then the
// repositories as a table under a heading. It returns where the cursor's
// row is.
func (a *App) settingsTable(rows []settingRow, at int, focused bool, w int) ([]string, int) {
	s := a.styles
	labelW := 0
	var repoCells [][]string
	for _, row := range rows {
		label, _ := a.settingText(row)
		if row.kind == rowRepo {
			repoCells = append(repoCells, a.repoCells(row))
			continue
		}
		if row.kind != rowAddRepo && row.kind != rowAddHost {
			labelW = max(labelW, lipgloss.Width(label))
		}
	}
	// The repository's column is the flex one: the others keep their
	// width, and a long owner/name gives way keeping its end.
	header := []string{"repository", "watch", "drafts", "notify"}
	cells := append([][]string{header}, repoCells...)
	widths := columns(cells, w-2, 0, 2)
	widest := 0
	for _, c := range cells {
		widest = max(widest, lipgloss.Width(c[0]))
	}
	widths[0] = min(widths[0], widest)

	var lines []string
	cursorLine := 0
	// put draws row i: text, then value in its own colour except on the
	// cursor's row, which is one colour throughout.
	put := func(i int, text, value string, style, valueStyle lipgloss.Style) {
		mark := "  "
		if i == at {
			mark = "▸ "
			cursorLine = len(lines)
			style = s.activeRow
			if focused {
				style = s.cursor
			}
			valueStyle = style
		}
		lines = append(lines, a.fillTo(style.Render(mark+text)+valueStyle.Render(value), style, w))
		a.mark(target{pane: "settings", row: i}, lines[len(lines)-1:])
	}
	heading := false
	for i, row := range rows {
		label, value := a.settingText(row)
		switch row.kind {
		case rowRepo:
			if !heading {
				heading = true
				lines = append(lines, "", s.muted.Render("  "+tableRow(header, widths)))
			}
			put(i, tableRow(a.repoCells(row), widths), "", s.body, s.body)
		case rowAddRepo, rowAddHost:
			if !heading && row.kind == rowAddRepo {
				lines = append(lines, "")
			}
			put(i, label, "", s.muted, s.muted)
		case rowUnset, rowHost, rowSignIn, rowPoll, rowHostAI, rowTheme, rowGraph, rowEditor, rowAgent, rowAIModel, rowAIThinking, rowInstructions,
			rowLayout, rowRailPosition, rowFold, rowSeen, rowTint, rowMarkdown, rowHints, rowCommentKind, rowIgnore:
			put(i, cell(label, labelW, false)+"  ", value, s.body, a.valueStyle(row))
		}
	}
	return lines, cursorLine
}

func tableRow(cells []string, widths []int) string {
	parts := make([]string, len(cells))
	for i, c := range cells {
		if i == 0 {
			c = clipLeft(c, widths[i])
		}
		parts[i] = cell(c, widths[i], false)
	}
	return strings.Join(parts, "  ")
}

func (a *App) repoCells(row settingRow) []string {
	h := a.opts.Config.Hosts[row.host]
	r := h.Repos[row.repo]
	notify := "all"
	if len(r.Notify) > 0 {
		parts := make([]string, len(r.Notify))
		for i, n := range r.Notify {
			parts[i] = string(n)
		}
		notify = strings.Join(parts, ", ")
	}
	watch := "all"
	if r.WatchWhat() == config.WatchInvolved {
		watch = "involved"
	}
	drafts := "yes"
	if !r.ListsDrafts() {
		drafts = "no"
	}
	return []string{r.Name, watch, drafts, notify}
}

// valueStyle colours a value by what it is: on in the ok colour, off muted.
func (a *App) valueStyle(row settingRow) lipgloss.Style {
	s := a.styles
	_, value := a.settingText(row)
	switch value {
	case "ON":
		return s.ok
	case "OFF", "none", "nothing", "default":
		return s.muted
	}
	return s.body
}

// fillTo pads line to w cells in style.
func (a *App) fillTo(line string, style lipgloss.Style, w int) string {
	if pad := w - lipgloss.Width(line); pad > 0 {
		return line + style.Render(spaces(pad))
	}
	return line
}

// settingsBoxKeys are the keys the settings box shows in its edge, for
// the row under the cursor.
func (a *App) settingsBoxKeys(rows []settingRow, at int) [][2]string {
	if at >= len(rows) {
		return nil
	}
	switch rows[at].kind {
	case rowRepo:
		return [][2]string{{"w", "watch"}, {"D", "drafts"}, {"N", "notify"}, {"a", "add"}, {"d", "remove"}}
	case rowAddRepo, rowAddHost:
		return [][2]string{{"⏎", "add"}}
	case rowSignIn, rowPoll, rowHostAI:
		return [][2]string{{"⏎", "change"}, {"a", "add repository"}, {"d", "remove host"}}
	case rowAIModel:
		return [][2]string{{"⏎", "edit"}, {"d", "default"}}
	case rowAIThinking:
		return [][2]string{{"⏎", "change"}, {"d", "default"}}
	case rowInstructions:
		return [][2]string{{"⏎", "edit"}, {"d", "default"}}
	case rowUnset, rowHost, rowTheme, rowGraph, rowEditor, rowAgent, rowLayout, rowRailPosition, rowFold, rowSeen, rowTint, rowMarkdown, rowHints, rowCommentKind, rowIgnore:
	}
	return [][2]string{{"⏎", "change"}}
}

// settingsFooter is the line under the boxes: what is being typed, or the
// selected setting's choices, the current one in brackets, and what it
// means.
func (a *App) settingsFooter(w int) []string {
	s := a.styles
	st := &a.settings
	if st.area != nil {
		out := st.area.rows(s, max(w-4, 10), 8)
		for i := range out {
			out[i] = s.body.Render("  ") + out[i]
		}
		return append(out, s.muted.Render("  ctrl+s save · "+st.area.hint("cancel")+" · empty keeps trail's own"))
	}
	if st.input != nil {
		return []string{
			s.accentBold.Render("  "+st.label+"  ") + st.input.line(s, max(w-lipgloss.Width(st.label)-6, 10)),
			s.muted.Render("  ⏎ save · " + st.input.hint("cancel")),
		}
	}
	where := a.opts.ConfigPath
	switch {
	case where == "":
		where = "no config file: changes last until you quit"
	case a.opts.Own:
		where += " · the same as your terminal app's"
	case a.opts.Shared:
		where = "saved for you on the server, not in your terminal's config"
	default:
		const note = " · trail watch reads it on its next poll"
		where = clipLeft(where, max(a.width-2-len(note), 10)) + note
	}
	rows := a.settingRows()
	at := a.rowCursor()
	if at >= len(rows) {
		return []string{s.muted.Render("  " + where)}
	}
	row := rows[at]
	label, _ := a.settingText(row)
	choices, current, about := a.settingChoices(row)
	line := ""
	if len(choices) > 0 {
		parts := make([]string, len(choices))
		for i, c := range choices {
			if i == current {
				parts[i] = s.accentBold.Render("[" + c + "]")
			} else {
				parts[i] = s.muted.Render(c)
			}
		}
		choose := func() string {
			return s.body.Render("  "+strings.TrimSpace(label)+": ") + strings.Join(parts, s.muted.Render(" · "))
		}
		// The first choices give way, so the line shows the current one.
		for ; current > 2 && lipgloss.Width(choose()) > a.width; current-- {
			parts = parts[1:]
			parts[0] = s.muted.Render("…")
		}
		line = choose()
		if about != "" {
			line += s.muted.Render("  " + about)
		}
	} else if about != "" {
		line = s.muted.Render("  " + about)
	}
	return []string{ansi.Truncate(line, a.width, "…"), s.faint.Render(ansi.Truncate("  "+where, a.width, "…"))}
}

// settingChoices are what ⏎ cycles a row through, which one it is now, and
// one line on what the setting does.
func (a *App) settingChoices(row settingRow) (choices []string, current int, about string) {
	cfg := a.opts.Config
	var h config.Host
	if row.host < len(cfg.Hosts) {
		h = cfg.Hosts[row.host]
	}
	index := func(list []string, v string) int { return max(slices.Index(list, v), 0) }
	switch row.kind {
	case rowSignIn:
		list := []string{"gh", "keychain", "env"}
		about := map[config.SignIn]string{
			config.SignInGH:       "gh auth token --hostname " + h.Name,
			config.SignInKeychain: "the system keychain, service trail, account " + h.Name,
			config.SignInEnv:      "read from $" + h.TokenEnv + " once, when trail starts",
		}[h.SignInWith()]
		return list, index(list, string(h.SignInWith())), about
	case rowPoll:
		list := make([]string, len(pollChoices))
		for i, d := range pollChoices {
			list[i] = shortDuration(d)
		}
		return list, index(list, shortDuration(h.PollEvery())), "how often trail watch asks this host"
	case rowHostAI:
		if h.AI {
			return []string{"OFF", "ON"}, 1, "this host's code may go to the AI agent"
		}
		return []string{"OFF", "ON"}, 0, "its code never goes to the AI agent"
	case rowRepo:
		return nil, 0, "w all or only where you're involved · D drafts listed or left out · N what notifies you · d remove"
	case rowAddRepo:
		return nil, 0, "a repository on " + h.Name + ", as owner/name"
	case rowAddHost:
		return nil, 0, "a GitHub or GitHub Enterprise host, such as github.example.com"
	case rowTheme:
		return a.settings.themes, index(a.settings.themes, a.themeName()), ""
	case rowGraph:
		list := make([]string, len(graphChoices))
		for i, n := range graphChoices {
			list[i] = fmt.Sprint(n)
		}
		return list, index(list, fmt.Sprint(cfg.GraphLimit())), "functions the path graph draws"
	case rowEditor:
		list := make([]string, len(editorChoices))
		for i, n := range editorChoices {
			list[i] = percent(n)
		}
		return list, index(list, percent(cfg.EditorSize())), "how much of the screen your editor takes"
	case rowAgent:
		list := []string{"none", "claude", "pi"}
		v := string(cfg.AI.Agent)
		if v == "" {
			v = "none"
		}
		return list, index(list, v), "a fresh session per review; it suggests, it never reviews"
	case rowAIModel:
		return nil, 0, "model passed to the agent (e.g. gateway/heavy-1 or sonnet); empty uses the agent's default"
	case rowAIThinking:
		list := make([]string, len(thinkingChoices))
		for i, t := range thinkingChoices {
			if t == config.ThinkingDefault {
				list[i] = "default"
			} else {
				list[i] = string(t)
			}
		}
		v := string(cfg.AI.Thinking)
		if v == "" {
			v = "default"
		}
		return list, index(list, v), "reasoning level passed to pi; default uses pi's own setting"
	case rowInstructions:
		return nil, 0, "what the review prompt asks of the agent; the answer's format is always added"
	case rowLayout:
		list := []string{string(config.LayoutUnified), string(config.LayoutSideBySide)}
		return list, index(list, string(cfg.Review.Layout)), "how a diff opens; t switches it"
	case rowRailPosition:
		list := []string{string(config.RailSidebar), string(config.RailTop)}
		pos := string(cfg.Review.RailPosition)
		if pos == "" {
			pos = string(config.RailSidebar)
		}
		return list, index(list, pos), "where the call tree sits in the review; | switches it"
	case rowFold:
		return onOffChoices(a.foldUnchanged(), "a whole file opens with unchanged runs folded to three lines; o unfolds them")
	case rowSeen:
		return onOffChoices(a.seenOnScroll(), "a hunk counts as seen once its last line has been on screen")
	case rowTint:
		return onOffChoices(a.lineTint(), "changed lines sit on a red or green background, not only their changed tokens")
	case rowMarkdown:
		return onOffChoices(a.renderMarkdown(), "a Markdown file opens rendered, its changed blocks marked; p switches to its source")
	case rowHints:
		return onOffChoices(a.jumpHints(), "marks where ]c [c ]s [s ]] [[ land")
	case rowCommentKind:
		list := make([]string, len(commentKinds))
		for i, k := range commentKinds {
			list[i] = string(k)
		}
		return list, index(list, string(a.defaultKind())), "what cc writes"
	case rowIgnore:
		return nil, 0, "files the review leaves out, as glob patterns, comma separated"
	case rowUnset, rowHost:
	}
	return nil, 0, ""
}

func onOffChoices(on bool, about string) ([]string, int, string) {
	if on {
		return []string{"OFF", "ON"}, 1, about
	}
	return []string{"OFF", "ON"}, 0, about
}

// shortDuration writes 2m rather than 2m0s.
func shortDuration(d time.Duration) string {
	text := d.String()
	text = strings.TrimSuffix(text, "0s")
	return strings.TrimSuffix(text, "0m")
}

func (a *App) settingText(row settingRow) (label, value string) {
	cfg := a.opts.Config
	var h config.Host
	if row.host < len(cfg.Hosts) {
		h = cfg.Hosts[row.host]
	}
	switch row.kind {
	case rowHost:
		return h.Name, ""
	case rowSignIn:
		how := string(h.SignInWith())
		if h.SignInWith() == config.SignInEnv {
			how = "env $" + h.TokenEnv
		}
		return "sign in", how
	case rowPoll:
		return "check every", shortDuration(h.PollEvery())
	case rowHostAI:
		return "ai allowed", onOff(h.AI)
	case rowRepo:
		return h.Repos[row.repo].Name, ""
	case rowAddRepo:
		return "+ add a repository", ""
	case rowAddHost:
		return "+ add a host", ""
	case rowTheme:
		return "theme", a.themeName()
	case rowGraph:
		return "graph", fmt.Sprintf("%d functions", cfg.GraphLimit())
	case rowEditor:
		return "editor window", percent(cfg.EditorSize())
	case rowAgent:
		agent := string(cfg.AI.Agent)
		if agent == "" {
			agent = "none"
		}
		return "agent", agent
	case rowAIModel:
		if cfg.AI.Model == "" {
			return "model", "default"
		}
		return "model", cfg.AI.Model
	case rowAIThinking:
		if cfg.AI.Thinking == config.ThinkingDefault {
			return "thinking", "default"
		}
		return "thinking", string(cfg.AI.Thinking)
	case rowInstructions:
		if cfg.AI.Instructions == "" {
			return "instructions", "default"
		}
		return "instructions", "custom"
	case rowLayout:
		layout := string(cfg.Review.Layout)
		if layout == "" {
			layout = string(config.LayoutUnified)
		}
		return "diff layout", layout
	case rowRailPosition:
		pos := string(cfg.Review.RailPosition)
		if pos == "" {
			pos = string(config.RailSidebar)
		}
		return "tree position", pos
	case rowFold:
		return "fold unchanged", onOff(a.foldUnchanged())
	case rowSeen:
		return "seen on scroll", onOff(a.seenOnScroll())
	case rowTint:
		return "tint changed lines", onOff(a.lineTint())
	case rowMarkdown:
		return "render Markdown", onOff(a.renderMarkdown())
	case rowHints:
		return "jump hints", onOff(a.jumpHints())
	case rowCommentKind:
		return "comment kind", string(a.defaultKind())
	case rowIgnore:
		ignore := strings.Join(cfg.Review.Ignore, ", ")
		if ignore == "" {
			ignore = "nothing"
		}
		return "hide files", ignore
	case rowUnset:
	}
	return "", ""
}

func (a *App) hostStatus(host string) string {
	p, ok := a.settings.polls[host]
	switch {
	case !ok && a.opts.Shared:
		return "○ not checked yet"
	case !ok:
		return "○ not checked yet: is trail watch running?"
	case p.Error != "":
		return "● " + p.Error
	}
	text := "● connected · checked " + p.At.Local().Format("15:04")
	if p.Remaining >= 0 {
		text += fmt.Sprintf(" · %d calls left this hour", p.Remaining)
	}
	return text
}
