package tui_test

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/tui"
)

// mouse drives an app that has settled, by what its screen shows.
type mouse struct {
	t testing.TB
	m tea.Model
}

// settled stops tm's program and hands over its app, still connected.
func settled(t testing.TB, tm *teatest.TestModel) mouse {
	t.Helper()
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlC})
	return mouse{t: t, m: tm.FinalModel(t, teatest.WithFinalTimeout(waitFor))}
}

func (m mouse) screen() string { return ansi.Strip(m.m.View()) }

func (m mouse) rows() []string { return strings.Split(m.screen(), "\n") }

// at is the cell the first match of pattern starts at.
func (m mouse) at(pattern string) (x, y int) {
	m.t.Helper()
	re := regexp.MustCompile(pattern)
	for i, row := range m.rows() {
		if loc := re.FindStringIndex(row); loc != nil {
			return ansi.StringWidth(row[:loc[0]]), i
		}
	}
	require.Failf(m.t, "not on screen", "%s\n%s", pattern, m.screen())
	return 0, 0
}

func (m mouse) send(x, y int, b tea.MouseButton, a tea.MouseAction) {
	m.run(m.update(tea.MouseMsg{X: x, Y: y, Button: b, Action: a}))
}

func (m mouse) update(msg tea.Msg) tea.Cmd {
	_, cmd := m.m.Update(msg)
	return cmd
}

func (m mouse) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			m.run(c)
		}
	default:
		m.run(m.update(msg))
	}
}

func (m mouse) clickAt(x, y int) {
	m.send(x, y, tea.MouseButtonLeft, tea.MouseActionPress)
	m.send(x, y, tea.MouseButtonLeft, tea.MouseActionRelease)
}

func (m mouse) click(pattern string) {
	m.t.Helper()
	m.clickAt(m.at(pattern))
}

func (m mouse) doubleClick(pattern string) {
	m.t.Helper()
	x, y := m.at(pattern)
	m.clickAt(x, y)
	m.clickAt(x, y)
}

func (m mouse) drag(from, to string) {
	m.t.Helper()
	x, y := m.at(from)
	m.send(x, y, tea.MouseButtonLeft, tea.MouseActionPress)
	x, y = m.at(to)
	m.send(x, y, tea.MouseButtonLeft, tea.MouseActionMotion)
	m.send(x, y, tea.MouseButtonLeft, tea.MouseActionRelease)
}

func (m mouse) wheel(pattern string, ticks int) {
	m.t.Helper()
	x, y := m.at(pattern)
	b := tea.MouseButtonWheelDown
	if ticks < 0 {
		b, ticks = tea.MouseButtonWheelUp, -ticks
	}
	for range ticks {
		m.send(x, y, b, tea.MouseActionPress)
	}
}

func (m mouse) keys(ks ...tea.KeyMsg) {
	for _, k := range ks {
		m.run(m.update(k))
	}
}

func longFile(t *testing.T, review config.Review, keys ...tea.KeyMsg) mouse {
	t.Helper()
	return mouse{t: t, m: openLongFile(t, review, keys...)}
}

// firstLine is the number on the diff's first row.
func (m mouse) firstLine() string {
	m.t.Helper()
	row := []rune(m.rows()[2])
	n := regexp.MustCompile(`┃\s+(\d+)`).FindStringSubmatch(string(row))
	require.NotNil(m.t, n, "%s", m.screen())
	return n[1]
}

func TestMouse_CommentOnAClickedLine(t *testing.T) {
	t.Parallel()
	for _, layout := range []config.Layout{config.LayoutUnified, config.LayoutSideBySide} {
		t.Run(string(layout), func(t *testing.T) {
			t.Parallel()
			m := longFile(t, config.Review{Layout: layout})
			row := m.rows()[20]
			n := regexp.MustCompile(`(\d+)\s*[+-]?\s+\S[^│┃]*┃$`).FindStringSubmatch(row)
			require.NotNil(t, n, "%s", m.screen())

			m.clickAt(140, 20)
			m.keys(runes("c"), runes("c"))

			assert.Contains(t, m.screen(), fmt.Sprintf("big.go:%s", n[1]))
		})
	}
}

// A click puts the cursor on the word it's at.
func TestMouse_ClickANameToLookItUp(t *testing.T) {
	t.Parallel()
	m := longFile(t, config.Review{}, runes("j"))

	x, y := m.at(`H\(G\(item1000`)
	m.clickAt(x+2, y)
	m.keys(runes("K"))

	assert.Contains(t, m.screen(), "asked about 1000:10")
}

func TestMouse_DragSelectsLines(t *testing.T) {
	t.Parallel()
	m := longFile(t, config.Review{})
	m.send(100, 10, tea.MouseButtonLeft, tea.MouseActionPress)
	m.send(100, 13, tea.MouseButtonLeft, tea.MouseActionMotion)
	m.send(100, 13, tea.MouseButtonLeft, tea.MouseActionRelease)
	m.keys(runes("g"), runes("n"))
	require.Contains(t, m.screen(), "note · big.go · lines ")
	got := regexp.MustCompile(`lines (\d+)-(\d+)`).FindStringSubmatch(m.screen())
	require.NotNil(t, got)
	var from, to int
	_, err := fmt.Sscan(got[1], &from)
	require.NoError(t, err)
	_, err = fmt.Sscan(got[2], &to)
	require.NoError(t, err)
	assert.Equal(t, 3, to-from)
}

func TestMouse_WheelScrollsTheDiff(t *testing.T) {
	t.Parallel()
	m := longFile(t, config.Review{}, runes("g"), runes("g"))
	top := m.firstLine()

	m.wheel(`big\.go · difftastic`, 4)
	assert.NotEqual(t, top, m.firstLine())
	m.wheel(`big\.go · difftastic`, -4)
	assert.Equal(t, top, m.firstLine(), "as far back up")
}

// The wheel goes up past a comment box as tall as the ones it came down
// over: the cursor must not pull the view back.
func TestMouse_WheelPassesCommentBoxes(t *testing.T) {
	t.Parallel()
	m := longFile(t, config.Review{}, runes("g"), runes("g"))
	top := m.firstLine()
	for range 4 {
		m.keys(runes("5"), runes("j"), runes("c"), runes("c"))
		for range 8 {
			m.keys(runes("tall"), tea.KeyMsg{Type: tea.KeyEnter}, tea.KeyMsg{Type: tea.KeyEnter})
		}
		m.keys(runes("end"), tea.KeyMsg{Type: tea.KeyCtrlS})
	}
	m.wheel(`big\.go · difftastic`, 40)
	require.NotEqual(t, top, m.firstLine())
	m.wheel(`big\.go · difftastic`, -80)
	assert.Equal(t, top, m.firstLine())
}

func TestMouse_InlineBoxTakesTheFocus(t *testing.T) {
	t.Parallel()
	m := longFile(t, config.Review{}, runes("c"), runes("c"), runes("why this"), tea.KeyMsg{Type: tea.KeyCtrlS})
	m.click(`why this`)
	m.keys(runes("e"))
	assert.Contains(t, statusLine(m.m.View()), "NORMAL", "e edits the comment clicked")
}

func TestMouse_RailSelectsOpensAndFolds(t *testing.T) {
	t.Parallel()
	m := longFile(t, config.Review{})

	m.click(`▾ 1  F`)
	assert.Contains(t, m.screen(), "▸ 1  F", "the arrow folds")
	m.click(`▸ 1  F`)
	assert.Contains(t, m.screen(), "▾ 1  F", "and unfolds")

	m.click(`[ ▸] commits +…`)
	assert.Contains(t, statusLine(m.m.View()), "review", "one click only selects")
	m.doubleClick(`[ ▸] commits +…`)
	assert.Contains(t, statusLine(m.m.View()), "commits", "two open it")

	m.click(`overview`)
	assert.Contains(t, m.rows()[0], "overview")
	m.doubleClick(`F · 3 changes`)
	assert.Contains(t, m.rows()[0], "big.go", "the path's diff")
}

func TestMouse_NeverTypes(t *testing.T) {
	t.Parallel()
	m := longFile(t, config.Review{}, runes("c"), runes("c"), runes("zebra"))
	m.wheel(`zebra`, 2)
	m.wheel(`zebra`, -2)
	m.click(`zebra`)
	m.click(` settings `)
	m.keys(tea.KeyMsg{Type: tea.KeyCtrlS})
	assert.Contains(t, m.screen(), "zebra")
	assert.NotContains(t, m.screen(), "zebraj")
	assert.NotContains(t, m.screen(), "zebrak")
}

func TestMouse_FinderPicks(t *testing.T) {
	t.Parallel()
	m := longFile(t, config.Review{}, tea.KeyMsg{Type: tea.KeyCtrlP})
	m.doubleClick(`▸ .*F`)
	assert.NotContains(t, statusLine(m.m.View()), "INSERT", "the finder closed")
}

func TestMouse_HelpScrolls(t *testing.T) {
	t.Parallel()
	m := longFile(t, config.Review{}, runes("?"))
	require.Contains(t, m.screen(), "keys · diff")
	was := m.screen()
	m.wheel(`keys · diff`, 2)
	assert.NotEqual(t, was, m.screen())
	m.click(` settings `)
	assert.Contains(t, m.screen(), "keys · diff", "a click leaves the overlay")
}

func TestMouse_Inbox(t *testing.T) {
	t.Parallel()
	db, _ := inboxStore(t)
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
	waitForText(t, tm, "Store user emails on signup")
	m := settled(t, tm)

	m.click(`review requested`)
	assert.Contains(t, m.screen(), "Split settlement batches")
	assert.Contains(t, statusLine(m.m.View()), " inbox", "the box clicked has the focus")
	m.click(`Split settlement batches`)
	assert.Contains(t, statusLine(m.m.View()), "pull requests")
	m.doubleClick(`Split settlement batches`)
	assert.NotContains(t, statusLine(m.m.View()), "INSERT")

	m.click(`▾ accounts`)
	assert.Contains(t, m.screen(), "▸ accounts", "the arrow folds an owner")
}

func TestMouse_ScreensAndSettings(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(path, config.Config{}))
	db, _ := inboxStore(t)
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, ConfigPath: path})
	waitForText(t, tm, "Store user emails on signup")
	m := settled(t, tm)

	m.click(` settings `)
	require.Contains(t, m.screen(), "no hosts yet")
	m.click(`\d review`)
	before, err := config.Load(path)
	require.NoError(t, err)
	m.click(`layout`)
	unchanged, err := config.Load(path)
	require.NoError(t, err)
	assert.Equal(t, before, unchanged, "one click changes nothing")
	m.doubleClick(`layout`)
	changed, err := config.Load(path)
	require.NoError(t, err)
	assert.NotEqual(t, before, changed, "two change it")
	m.click(` inbox `)
	assert.Contains(t, m.screen(), "Store user emails on signup")
}

// A click clears a warning, as a key does.
func TestMouse_ClickUnderANotice(t *testing.T) {
	t.Parallel()
	m := longFile(t, config.Review{}, runes("S"))
	m.keys(runes("D"))
	require.Contains(t, m.screen(), "no comment is left out")
	m.click(`no comment is left out`)
	assert.NotContains(t, m.screen(), "no comment is left out", "a click dismisses it")
}
