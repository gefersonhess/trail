package tui_test

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
)

func mousePress(x, y int, btn tea.MouseButton) tea.MouseMsg {
	return tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: btn}
}

// Mouse wheel scrolls the diff in both unified and side-by-side layouts, and
// ignores non-press events.
func TestPathView_MouseWheel(t *testing.T) {
	t.Parallel()
	const cursorBg = "48;2;7;54;65" // solarized-dark panel
	for _, layout := range []config.Layout{config.LayoutUnified, config.LayoutSideBySide} {
		t.Run(string(layout), func(t *testing.T) {
			t.Parallel()
			model := openLongFile(t, config.Review{Layout: layout})
			// Initial View populates mouse hit rects.
			before := model.View()
			beforeLine := cursorLineText(t, before, cursorBg)

			// Motion / release events do nothing.
			model, _ = model.Update(tea.MouseMsg{X: 80, Y: 10, Action: tea.MouseActionRelease, Button: tea.MouseButtonWheelDown})
			assert.Equal(t, beforeLine, cursorLineText(t, model.View(), cursorBg))

			// Wheel down moves the cursor down by 3 lines.
			model, _ = model.Update(mousePress(80, 10, tea.MouseButtonWheelDown))
			downLine := cursorLineText(t, model.View(), cursorBg)
			assert.NotEqual(t, beforeLine, downLine)
			assert.Contains(t, downLine, "1002")

			// Wheel up moves back to the original line.
			model, _ = model.Update(mousePress(80, 10, tea.MouseButtonWheelUp))
			assert.Equal(t, beforeLine, cursorLineText(t, model.View(), cursorBg))
		})
	}
}

// Clicking a line in the diff box focuses diff and moves the cursor to that
// line; clicking a function in the sidebar graph focuses graph and selects
// it, and clicking the selected row again opens that step.
func TestPathView_MouseClick(t *testing.T) {
	t.Parallel()
	const cursorBg = "48;2;7;54;65" // solarized-dark panel

	t.Run("click diff line moves cursor", func(t *testing.T) {
		t.Parallel()
		for _, layout := range []config.Layout{config.LayoutUnified, config.LayoutSideBySide} {
			t.Run(string(layout), func(t *testing.T) {
				t.Parallel()
				model := openLongFile(t, config.Review{Layout: layout})
				view := model.View()
				lines := strings.Split(view, "\n")

				// Find the screen row containing item1010.
				targetY := -1
				for y, l := range lines {
					if strings.Contains(ansi.Strip(l), "item1010") {
						targetY = y
						break
					}
				}
				require.Greater(t, targetY, 1, "item1010 row should be visible")

				// Click inside the diff box (x=80 is past the 40-col sidebar).
				model, _ = model.Update(mousePress(80, targetY, tea.MouseButtonLeft))
				after := model.View()
				assert.Contains(t, cursorLineText(t, after, cursorBg), "item1010")
			})
		}
	})

	t.Run("click graph focuses, selects, and opens on second click", func(t *testing.T) {
		t.Parallel()
		model := openLongFile(t, config.Review{})
		lines := strings.Split(model.View(), "\n")

		// Find the sidebar row for H.
		hY := -1
		for y, l := range lines {
			if strings.Contains(ansi.Strip(l), "└○ H") {
				hY = y
				break
			}
		}
		require.Greater(t, hY, 1, "H row in graph sidebar")

		// First click focuses graph and selects H without switching step yet.
		model, _ = model.Update(mousePress(5, hY, tea.MouseButtonLeft))
		afterFirst := ansi.Strip(model.View())
		assert.Contains(t, afterFirst, "┏━ graph")
		assert.Contains(t, afterFirst, "F  big.go · difftastic")

		// Second click on the selected row opens H and returns focus to diff.
		model, _ = model.Update(mousePress(5, hY, tea.MouseButtonLeft))
		afterSecond := ansi.Strip(model.View())
		assert.Contains(t, afterSecond, "F › H")
		assert.Contains(t, afterSecond, "┏━ F › H")
	})

	t.Run("wheel over graph moves graph selection", func(t *testing.T) {
		t.Parallel()
		model := openLongFile(t, config.Review{})
		_ = model.View()

		model, _ = model.Update(mousePress(5, 5, tea.MouseButtonWheelDown))
		after := ansi.Strip(model.View())
		assert.Contains(t, after, "┏━ graph")
	})
}

// Clicking a tab in the top bar switches to that screen.
func TestApp_MouseClickTab(t *testing.T) {
	t.Parallel()
	model := openLongFile(t, config.Review{})
	top := ansi.Strip(strings.Split(model.View(), "\n")[0])

	settingsX := strings.Index(top, "settings")
	require.Greater(t, settingsX, 0, "settings tab in %q", top)

	model, _ = model.Update(mousePress(settingsX+1, 0, tea.MouseButtonLeft))
	assert.Contains(t, ansi.Strip(model.View()), "╭─ settings")

	// Clicking the categories sidebar focuses it.
	model, _ = model.Update(mousePress(5, 5, tea.MouseButtonLeft))
	assert.Contains(t, ansi.Strip(model.View()), "┏━ settings")

	inboxX := strings.Index(top, "inbox")
	require.Greater(t, inboxX, 0, "inbox tab in %q", top)

	model, _ = model.Update(mousePress(inboxX+1, 0, tea.MouseButtonLeft))
	assert.Contains(t, ansi.Strip(model.View()), "Inbox")
}

// cursorLineText returns the stripped text of the first diff row carrying the
// cursor background colour.
func cursorLineText(t *testing.T, view, cursorBg string) string {
	t.Helper()
	for _, l := range strings.Split(view, "\n") {
		if strings.Contains(l, cursorBg) && (strings.Contains(l, "┃") || strings.Contains(l, "│")) {
			return ansi.Strip(l)
		}
	}
	t.Fatalf("no diff row has cursor background %q", cursorBg)
	return ""
}
