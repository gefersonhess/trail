package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/protocol"
)

// failure is one thing that didn't work and why.
type failure struct {
	what, why string
}

// fail tells the reviewer something didn't work, in the error box: it stays
// over any screen until they close it (ADR 0029). what completes "couldn't".
// A notice is for the rest: what was done, or that a key has nothing to do.
func (a *App) fail(what string, err error) {
	a.logErr("app.failed", fmt.Errorf("couldn't %s: %w", what, err))
	a.show(failure{what: what, why: errorText(err)})
}

// refuse is fail for what can't work until the reviewer changes something,
// such as a setting.
func (a *App) refuse(what, why string) {
	a.show(failure{what: what, why: why})
}

func (a *App) show(f failure) {
	f.why = strings.TrimSpace(f.why)
	if slices.Contains(a.failures, f) {
		return
	}
	a.failures = append(a.failures, f)
	a.keys.reset()
	a.gHeld = false
}

// errorText is what the reviewer reads for err: the server's own message for
// an error answer, the whole chain otherwise.
func errorText(err error) string {
	var answer protocol.ErrorObject
	if errors.As(err, &answer) {
		return answer.Message
	}
	return err.Error()
}

// loadSaved is what fails when a review opens without its saved state.
const loadSaved = "load your saved drafts and progress"

func noGitHub(host string) string { return "no GitHub for " + host }

func noClone(repo string) string {
	return "no clone of " + repo + " yet: trail watch makes it on its next poll"
}

// failureKey answers a key while the error box is open, and reports whether
// it took it. A text box keeps every key but esc, so an error that arrives
// while typing eats none of the text.
func (a *App) failureKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	k := msg.String()
	switch {
	case k == "esc":
		a.failures = nil
	case a.textBox() != nil:
		return nil, false
	case k == "enter", k == "q", k == "-":
		a.failures = nil
	case k == "y":
		text, what := a.failureText(), "the error"
		if len(a.failures) > 1 {
			what = "the errors"
		}
		a.failures = nil
		return copyText(a, text, what), true
	}
	return nil, true
}

func (a *App) failureText() string {
	var b strings.Builder
	for _, f := range a.failures {
		b.WriteString("couldn't " + f.what + ": " + f.why + "\n")
	}
	return b.String()
}

// failureOverlay draws the error box centred over lines, the screen.
func (a *App) failureOverlay(lines []string, height int) []string {
	s := a.styles
	w := max(min(a.width-4, proseMax), 8)
	var rows []string
	for i, f := range a.failures {
		if i > 0 {
			rows = append(rows, "")
		}
		rows = append(rows, wrapIn(s.danger.Bold(true), "✗ couldn't "+f.what, w-4)...)
		for _, l := range wrapIn(s.body, f.why, w-6) {
			rows = append(rows, s.body.Render("  ")+l)
		}
	}
	title := "error"
	if len(a.failures) > 1 {
		title = count(len(a.failures), "error")
	}
	keys := [][2]string{{"esc", "close"}}
	if a.textBox() == nil {
		keys = append(keys, [2]string{"y", "copy"})
	}
	if room := max(height-4, 1); len(rows) > room {
		rows = append(rows[:room-1], s.muted.Render("… y copies all of it"))
	}
	b := a.render(box{title: title, tone: toneDanger, rows: rows, keys: keys}, w, boxFocused)
	return place(lines, b, w, height, a.width)
}

// failed is why a pane has nothing to show, in the place of what is missing.
func (s styles) failed(why string) string {
	return s.danger.Render("✗ " + why)
}
