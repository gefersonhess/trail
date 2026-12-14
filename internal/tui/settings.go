package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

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
	rowAgent
	rowLayout
	rowFold
	rowSeen
	rowCommentKind
	rowIgnore
)

type settingRow struct {
	kind rowKind
	host int
	repo int
}

// settings is the settings screen: a list of rows, each a value ⏎ changes.
type settings struct {
	cursor int
	polls  map[string]store.Poll
	// input is open while a host, a repository or the ignore patterns are
	// typed; done takes what was typed.
	input *textinput.Model
	label string
	done  func(a *App, text string) tea.Cmd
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
	pollChoices   = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 30 * time.Minute}
	graphChoices  = []int{15, 30, 60, 120}
	agentChoices  = []config.Agent{config.AgentNone, config.AgentClaude, config.AgentPi}
	notifyChoices = [][]config.Notify{nil, {config.NotifyRequests, config.NotifyReplies}, {config.NotifyReplies}, {config.NotifyRequests}}
)

func (a *App) settingRows() []settingRow {
	var rows []settingRow
	for i, h := range a.opts.Config.Hosts {
		rows = append(rows, settingRow{kind: rowHost, host: i}, settingRow{kind: rowSignIn, host: i},
			settingRow{kind: rowPoll, host: i}, settingRow{kind: rowHostAI, host: i})
		for j := range h.Repos {
			rows = append(rows, settingRow{kind: rowRepo, host: i, repo: j})
		}
		rows = append(rows, settingRow{kind: rowAddRepo, host: i})
	}
	rows = append(rows, settingRow{kind: rowAddHost})
	for _, k := range []rowKind{rowTheme, rowGraph, rowAgent, rowLayout, rowFold, rowSeen, rowCommentKind, rowIgnore} {
		rows = append(rows, settingRow{kind: k})
	}
	return rows
}

var settingsKeys = []string{"j", "k", "down", "up", "gg", "G", "enter", " ", "w", "N", "a", "d"}

func (a *App) settingsKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	st := &a.settings
	if st.input != nil {
		switch msg.String() {
		case "esc":
			st.input = nil
		case "enter":
			text := strings.TrimSpace(st.input.Value())
			done := st.done
			st.input = nil
			if text != "" || st.label == "ignore" {
				return done(a, text), true
			}
		default:
			in, cmd := st.input.Update(msg)
			st.input = &in
			return cmd, true
		}
		return nil, true
	}
	cmd, _, ok := a.keys.feed(msg.String(), settingsKeys, false)
	if !ok {
		return nil, true
	}
	rows := a.settingRows()
	switch cmd {
	case "":
		return nil, false
	case "j", "down":
		st.cursor = min(st.cursor+1, len(rows)-1)
		return nil, true
	case "k", "up":
		st.cursor = max(st.cursor-1, 0)
		return nil, true
	case "gg":
		st.cursor = 0
		return nil, true
	case "G":
		st.cursor = len(rows) - 1
		return nil, true
	}
	if st.cursor >= len(rows) {
		return nil, true
	}
	return a.changeSetting(rows[st.cursor], cmd), true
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
		all, err := loadThemes()
		if err != nil {
			a.notice = errorText(err)
			return nil
		}
		name := next(sortedKeys(all), a.opts.Theme.name)
		cfg.Theme = name
		a.opts.Theme = Theme{name: name, palette: all[name]}
		a.styles = newStyles(a.opts.Theme)
	case rowGraph:
		if !activate {
			return nil
		}
		cfg.Graph.Limit = next(graphChoices, cfg.GraphLimit())
	case rowAgent:
		if !activate {
			return nil
		}
		cfg.AI.Agent = next(agentChoices, cfg.AI.Agent)
	case rowLayout:
		if !activate {
			return nil
		}
		cfg.Review.Layout = config.LayoutSideBySide
		if cfg.Review.Layout == a.opts.Config.Review.Layout {
			cfg.Review.Layout = config.LayoutUnified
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
			a.notice = "a repository is owner/name"
			return nil
		}
		cfg.Hosts[host].Repos = append(slices.Clone(cfg.Hosts[host].Repos), config.Repo{Name: name})
		return a.saveConfig(cfg)
	})
}

func (a *App) ask(label, value string, done func(a *App, text string) tea.Cmd) tea.Cmd {
	in := textinput.New()
	in.Prompt = ""
	in.SetValue(value)
	in.Focus()
	in.Cursor.SetMode(cursor.CursorStatic)
	a.settings.input, a.settings.label, a.settings.done = &in, label, done
	return nil
}

// saveConfig keeps cfg when it is valid and writes it, where trail watch
// reads it on its next poll.
func (a *App) saveConfig(cfg config.Config) tea.Cmd {
	if a.opts.ConfigPath == "" {
		a.notice = "no config file: the change lasts until you quit"
		a.opts.Config = cfg
		return nil
	}
	if err := config.Save(a.opts.ConfigPath, cfg); err != nil {
		a.notice = errorText(err)
		return nil
	}
	a.opts.Config = cfg
	a.notice = "saved"
	return nil
}

// next is the choice after cur, or the first when cur isn't one.
func next[T comparable](choices []T, cur T) T {
	return choices[(slices.Index(choices, cur)+1)%len(choices)]
}

func toggled(was bool) *bool {
	v := !was
	return &v
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func (a *App) settingsLines(height int) []string {
	s := a.styles
	cfg := a.opts.Config
	rows := a.settingRows()
	st := &a.settings
	st.cursor = min(st.cursor, len(rows)-1)
	lines := []string{""}
	at := 0
	header := func(text string) {
		lines = append(lines, "", s.title.Render("  "+text))
	}
	header("hosts and repositories")
	if len(cfg.Hosts) == 0 {
		lines = append(lines, s.muted.Render("  no hosts yet: add one and trail watch starts filling the inbox"))
	}
	for i, row := range rows {
		if row.kind == rowTheme {
			header("appearance and review")
		}
		if row.kind == rowHost && i > 0 {
			lines = append(lines, "")
		}
		label, value := a.settingText(row)
		style, valueStyle := s.muted, s.body
		if row.kind == rowHost {
			style = s.accentBold
		}
		if i == st.cursor {
			style, valueStyle = s.cursor, s.cursor
			at = len(lines)
		}
		lines = append(lines, a.fill(style.Render(label)+valueStyle.Render(value), style))
	}
	if st.input != nil {
		lines = append(lines, "", s.accentBold.Render("  "+st.label+"  ")+st.input.View(), s.muted.Render("  ⏎ save · esc cancel"))
		at = len(lines) - 1
	}
	where := a.opts.ConfigPath
	if where == "" {
		where = "no config file"
	}
	lines = append(lines, "", s.muted.Render("  "+where+" · trail watch reads it on its next poll"))
	return scrollTo(lines, at, height)
}

func (a *App) settingText(row settingRow) (label, value string) {
	cfg := a.opts.Config
	var h config.Host
	if row.host < len(cfg.Hosts) {
		h = cfg.Hosts[row.host]
	}
	switch row.kind {
	case rowHost:
		return "  " + h.Name, "  " + a.hostStatus(h.Name) + "   a add repository · d remove host"
	case rowSignIn:
		how := "my gh login (gh auth token)"
		switch h.SignInWith() {
		case config.SignInKeychain:
			how = "a token in the system keychain"
		case config.SignInEnv:
			how = "the token in $" + h.TokenEnv + ", read when trail starts"
		case config.SignInGH:
		}
		return "      sign in      ", how
	case rowPoll:
		return "      check every  ", h.PollEvery().String()
	case rowHostAI:
		allowed := "no: its code never goes to the AI agent"
		if h.AI {
			allowed = "yes"
		}
		return "      ai allowed   ", allowed
	case rowRepo:
		r := h.Repos[row.repo]
		notify := "everything"
		if len(r.Notify) > 0 {
			parts := make([]string, len(r.Notify))
			for i, n := range r.Notify {
				parts[i] = string(n)
			}
			notify = strings.Join(parts, ", ")
		}
		watch := "all pull requests"
		if r.WatchWhat() == config.WatchInvolved {
			watch = "only where I'm involved"
		}
		text := fmt.Sprintf("%-24s  w %-24s N notify %s", r.Name, watch, notify)
		return "      ", text
	case rowAddRepo:
		return "      + add a repository", ""
	case rowAddHost:
		return "  + add a host", ""
	case rowTheme:
		return "  theme           ", a.opts.Theme.name
	case rowGraph:
		return "  graph           ", fmt.Sprintf("draw up to %d functions", cfg.GraphLimit())
	case rowAgent:
		agent := "none"
		switch cfg.AI.Agent {
		case config.AgentClaude:
			agent = "claude code, a fresh session per review"
		case config.AgentPi:
			agent = "pi, a fresh session per review"
		case config.AgentNone:
		}
		return "  ai agent        ", agent
	case rowLayout:
		layout := string(cfg.Review.Layout)
		if layout == "" {
			layout = string(config.LayoutUnified)
		}
		return "  diff layout     ", layout
	case rowFold:
		return "  fold unchanged  ", onOff(a.foldUnchanged())
	case rowSeen:
		return "  seen on scroll  ", onOff(a.seenOnScroll())
	case rowCommentKind:
		return "  comment kind    ", string(a.defaultKind()) + ", what cc writes"
	case rowIgnore:
		ignore := strings.Join(cfg.Review.Ignore, ", ")
		if ignore == "" {
			ignore = "nothing"
		}
		return "  hide files      ", ignore
	case rowUnset:
	}
	return "", ""
}

func (a *App) hostStatus(host string) string {
	p, ok := a.settings.polls[host]
	switch {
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
