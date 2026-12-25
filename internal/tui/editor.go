package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/tui/terminal"
)

type (
	// editMsg is the file to open, once it is known which one that is.
	editMsg struct {
		file editFile
		line int
		// full is true to give the editor the whole screen.
		full bool
		err  error
	}
	floatingMsg struct {
		editor *floatingEditor
		err    error
	}
	// drawnMsg says the floating editor has something new to show.
	drawnMsg  struct{}
	editorMsg struct {
		file editFile
		err  error
	}
)

// editFile is what the editor opens: the reviewer's own file, or a copy.
type editFile struct {
	path string
	// copied is the folder made for the copy, empty for their own file.
	copied string
	side   protocol.Side
}

func (f editFile) remove() error {
	if f.copied == "" {
		return nil
	}
	if err := os.RemoveAll(f.copied); err != nil {
		return fmt.Errorf("removing the copy: %w", err)
	}
	return nil
}

func reviewerEditor() []string {
	return strings.Fields(cmp.Or(os.Getenv("VISUAL"), os.Getenv("EDITOR")))
}

// edit opens the reviewer's editor at the cursor's line, on the version of the
// file that line is in: their own file when their checkout is at the head
// under review, or else a copy.
func (r *review) edit(a *App, lines []diffLine, full bool) tea.Cmd {
	if a.editor != nil {
		a.editor.hidden, a.editor.found = false, true
		return nil
	}
	if len(reviewerEditor()) == 0 {
		a.refuse("open the file", "set $VISUAL or $EDITOR first")
		return nil
	}
	if r.opened == nil || a.editing {
		return nil
	}
	a.editing = true
	path, side, line := r.pv.current().file, protocol.SideHead, 1
	if r.pv.cursor < len(lines) {
		if l := lines[r.pv.cursor]; l.kind == lineDel {
			side, line = protocol.SideBase, l.old
			path = cmp.Or(r.files[path].OldPath, path)
		} else {
			line = max(l.new, 1)
		}
	}
	id, head, repo := r.opened.Review, r.opened.Commits.Head, r.target.Repo
	return a.do(func(ctx context.Context) tea.Msg {
		if side == protocol.SideHead {
			if root, ok := checkoutAt(ctx, repo, head); ok {
				return editMsg{file: editFile{path: filepath.Join(root, path)}, line: line, full: full}
			}
		}
		var res protocol.FileResult
		if err := a.request(ctx, protocol.MethodReviewFile, map[string]any{"review": id, "side": side, "path": path}, &res); err != nil {
			return editMsg{err: err}
		}
		file, err := copyToRead(filepath.Base(path), res.Lines)
		file.side = side
		return editMsg{file: file, line: line, full: full, err: err}
	})
}

// checkoutAt is the root of the work tree repo is in, when head is checked
// out there. Git fails for a bare clone, which has no work tree.
func checkoutAt(ctx context.Context, repo, head string) (root string, ok bool) {
	//nolint:gosec // G204: the program is always git, and repo only follows -C.
	out, err := exec.CommandContext(ctx, "git", "-C", repo, "rev-parse", "HEAD", "--show-toplevel").Output()
	if err != nil {
		return "", false
	}
	at, root, ok := strings.Cut(strings.TrimSuffix(string(out), "\n"), "\n")
	return root, ok && at == head
}

// copyToRead writes lines to a file of their own that can't be written to, so
// nobody loses edits made in a file that is about to go.
func copyToRead(name string, lines []string) (editFile, error) {
	dir, err := os.MkdirTemp("", "trail-")
	if err != nil {
		return editFile{}, fmt.Errorf("making a folder for the copy: %w", err)
	}
	file := editFile{path: filepath.Join(dir, name), copied: dir}
	if err := os.WriteFile(file.path, []byte(strings.Join(lines, "\n")+"\n"), 0o400); err != nil {
		return editFile{}, errors.Join(fmt.Errorf("writing the copy: %w", err), file.remove())
	}
	return file, nil
}

func editorArgs(file editFile, line int) []string {
	return append(reviewerEditor(), "+"+strconv.Itoa(line), file.path)
}

// editFull gives the editor the whole screen until it closes.
func editFull(file editFile, line int) tea.Cmd {
	args := editorArgs(file, line)
	cmd := exec.Command(args[0], args[1:]...) //nolint:gosec // G204: the reviewer's own editor, from their environment.
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editorMsg{file: file, err: err} })
}

// floatingEditor is the reviewer's editor in a box over the review.
type floatingEditor struct {
	term *terminal.Terminal
	file editFile
	// hidden is true while the editor runs without its window.
	hidden bool
	// found is true when a key that opens a file brought this editor back
	// instead.
	found bool
}

func (e *floatingEditor) name() string { return filepath.Base(e.file.path) }

// hideKey hides the floating editor and brings it back. It is the one key the
// editor never gets.
const hideKey = "ctrl+z"

const (
	// editorShare is how much of the screen the floating editor takes, in
	// percent: the diff stays in view around it.
	editorShare = 90
	// editorEdges are the cells its box takes: a border on each side, and a
	// space inside it left and right.
	editorEdgesX, editorEdgesY = 4, 2
)

// editorRegion is where on screen the floating editor's box is.
func (a *App) editorRegion() region {
	body := max(a.height-2, 0)
	w, h := a.width*editorShare/100, body*editorShare/100
	return region{x: (a.width - w) / 2, y: 1 + (body-h)/2, w: w, h: h}
}

func (a *App) editFloating(file editFile, line int) tea.Cmd {
	at, p := a.editorRegion(), a.styles.p
	opts := terminal.Options{Width: at.w - editorEdgesX, Height: at.h - editorEdgesY}
	if p.Text != "" && p.Bg != "" {
		opts.Foreground, opts.Background = p.Text, p.Bg
	}
	args := editorArgs(file, line)
	return a.do(func(context.Context) tea.Msg {
		term, err := a.startTerminal(args, opts)
		if err != nil {
			return floatingMsg{err: errors.Join(err, file.remove())}
		}
		return floatingMsg{editor: &floatingEditor{term: term, file: file}}
	})
}

// watchEditor waits for the floating editor to draw or close.
func (a *App) watchEditor() tea.Cmd {
	e := a.editor
	return a.do(func(ctx context.Context) tea.Msg {
		if ended, err := e.term.Next(ctx); ended || err != nil {
			return editorMsg{file: e.file, err: err}
		}
		return drawnMsg{}
	})
}

// updateEditor answers what the floating editor has first call on: while its
// window shows, that is every key and the mouse.
func (a *App) updateEditor(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case floatingMsg:
		if msg.err != nil {
			a.editing = false
			a.fail("run your editor", msg.err)
			return nil, true
		}
		a.editor = msg.editor
		a.resizeEditor()
		return a.watchEditor(), true
	case drawnMsg:
		return a.watchEditor(), true
	case editorMsg:
		a.editor, a.editing = nil, false
		if msg.err != nil {
			a.fail("run your editor", msg.err)
		}
		if err := msg.file.remove(); err != nil {
			a.fail("clean up after your editor", err)
		}
		// Bubble Tea turns the mouse off for the editor and leaves it off.
		return tea.EnableMouseCellMotion, true
	}
	if a.editor == nil {
		return nil, false
	}
	if k, ok := msg.(tea.KeyMsg); ok && k.String() == hideKey {
		a.editor.hidden, a.editor.found = !a.editor.hidden, false
		return nil, true
	}
	if a.editor.hidden {
		return nil, false
	}
	switch msg := msg.(type) {
	case tea.KeyMsg:
		a.editor.term.Key(msg)
		return nil, true
	case tea.MouseMsg:
		at := a.editorRegion()
		msg.X -= at.x + editorEdgesX/2
		msg.Y -= at.y + editorEdgesY/2
		if (region{w: at.w - editorEdgesX, h: at.h - editorEdgesY}).has(msg.X, msg.Y) {
			a.editor.term.Mouse(msg)
		}
		return nil, true
	}
	return nil, false
}

// resizeEditor fits the floating editor to the window.
func (a *App) resizeEditor() {
	if a.editor == nil {
		return
	}
	at := a.editorRegion()
	if err := a.editor.term.Resize(at.w-editorEdgesX, at.h-editorEdgesY); err != nil {
		a.fail("resize your editor", err)
	}
}

// overEditor draws the floating editor over lines, the screen's body.
func (a *App) overEditor(lines []string, height int) []string {
	at := a.editorRegion()
	b := box{
		title: a.editor.name(), tone: toneContext, exact: true,
		rows: a.editor.term.Rows(a.styles.bodyAnsi.open),
		keys: [][2]string{{hideKey, "hide"}, {"quit", "your editor to close it"}},
	}
	switch f := a.editor.file; {
	case f.copied == "":
		b.tag = "your file"
	case f.side == protocol.SideBase:
		b.tag = "the old version, read-only"
	default:
		b.tag = "the version under review, read-only"
	}
	return placeAt(lines, a.render(b, at.w, boxFocused), at.w, height, a.width, at.y-1, at.x)
}

// editorStatus is the status line while the editor's window shows.
func (a *App) editorStatus() string {
	s := a.styles
	does := "  has every key but " + hideKey + " until you quit it"
	if a.editor.found {
		does = "  was still open: quit it to open another file"
	}
	return a.fill(s.bar.Foreground(s.p.Accent).Bold(true).Render(" editor")+s.bar.Render(does), s.bar)
}

// quit ends the app. With an editor hidden it asks for key again, since the
// editor goes too, and what isn't saved in it.
func (a *App) quit(key string) tea.Cmd {
	if a.editor == nil || a.quitAsked == key {
		return tea.Quit
	}
	a.quitAsked = key
	a.warn(fmt.Sprintf("%s is still open in your editor: %s brings it back, %s again quits and drops what you haven't saved", a.editor.name(), hideKey, key))
	return nil
}
