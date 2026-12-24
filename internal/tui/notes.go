package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/store"
)

// placedNote is a note with its lines moved to where its text is now. gone
// is true when that text is no longer in the file; the note then stays as
// near its old line as the file allows, so it can still be read and edited.
type placedNote struct {
	store.Note
	gone bool
}

func (n placedNote) last() int {
	return max(n.Line, n.EndLine)
}

func (n placedNote) where() string {
	at := fmt.Sprintf("line %d", n.Line)
	if n.EndLine > n.Line {
		at = fmt.Sprintf("lines %d-%d", n.Line, n.EndLine)
	}
	if n.gone {
		at += " · its line changed"
	}
	return at
}

// place finds a note's line by its text, nearest to where it was written.
// Until the file's diff has loaded, the note keeps the lines it was saved
// with.
func (r *review) place(n store.Note) placedNote {
	p := placedNote{Note: n}
	doc := r.diffs[n.Path]
	if doc == nil {
		return p
	}
	text := doc.side(n.Side)
	was := p.last()
	now, ok := doc.noteAt[n.ID]
	if !ok {
		now = nearestLine(text, n.Anchor, was)
		doc.noteAt[n.ID] = now
	}
	if now == 0 {
		p.gone = true
		now = min(was, len(text))
	}
	p.Line = max(n.Line+now-was, min(now, 1))
	if n.EndLine != 0 {
		p.EndLine = now
	}
	return p
}

// nearestLine is the line closest to line from that reads text, or 0.
func nearestLine(lines []string, text string, from int) int {
	found := 0
	for i, l := range lines {
		if strings.TrimSpace(l) == text && (found == 0 || max(i+1-from, from-i-1) < from-found) {
			found = i + 1
		}
	}
	return found
}

func (d *diffDoc) side(s store.Side) []string {
	if s == store.SideBase {
		return d.oldText
	}
	return d.newText
}

// notesOn are the notes whose lines include l.
func (r *review) notesOn(file string, l diffLine) []placedNote {
	side, line := sideOf(l)
	if line == 0 || l.kind == lineFold {
		return nil
	}
	var out []placedNote
	for _, n := range r.state.Notes {
		if n.Path != file || n.Side != side {
			continue
		}
		if p := r.place(n); line >= p.Line && line <= p.last() {
			out = append(out, p)
		}
	}
	return out
}

// writeNote edits the note on the cursor's line, or starts one on the line
// or the selection.
func (r *review) writeNote(a *App, lines []diffLine) tea.Cmd {
	if len(lines) == 0 {
		return nil
	}
	file := r.pv.current().file
	from, to := r.pv.selection()
	selecting := r.pv.visual >= 0
	r.pv.visual = -1
	last := lines[min(to, len(lines)-1)]
	if last.kind == lineFold {
		a.notice = "a note needs a line: o unfolds these"
		return nil
	}
	if on := r.notesOn(file, last); len(on) > 0 && !selecting {
		n := on[len(on)-1]
		r.openNote(n)
		return nil
	}
	doc := r.diffs[file]
	if doc == nil {
		return nil
	}
	side, end := sideOf(last)
	start := end
	for _, l := range lines[from:min(to, len(lines)-1)] {
		if s, line := sideOf(l); s == side && line != 0 {
			start = min(start, line)
		}
	}
	n := store.Note{
		ID: newCommentID(), Path: file, Side: side, Line: start,
		Anchor: strings.TrimSpace(at(doc.side(side), end)), Created: time.Now(),
	}
	if start != end {
		n.EndLine = end
	}
	r.openNote(placedNote{Note: n})
	return nil
}

func (r *review) openNote(n placedNote) {
	r.openCompose(fmt.Sprintf("note · %s · %s · only you see it", n.Path, n.where()), store.Comment{}, -1, n.Body)
	r.popup.note = &n.Note
	r.popup.text.Edit()
}

// saveNote keeps n with body as its text. An empty body deletes it.
func (r *review) saveNote(a *App, n store.Note, body string) tea.Cmd {
	i := slices.IndexFunc(r.state.Notes, func(o store.Note) bool { return o.ID == n.ID })
	switch {
	case i < 0 && body == "":
		return nil
	case i < 0:
		n.Body = body
		r.state.Notes = append(r.state.Notes, n)
	case body == "":
		r.state.Notes = slices.Delete(r.state.Notes, i, i+1)
		a.notice = "note deleted"
	default:
		r.state.Notes[i].Body = body
	}
	return a.save()
}

// noteLines are the overview's list of notes, by file and line.
func (r *review) noteLines(a *App, w int) []string {
	notes := make([]placedNote, 0, len(r.state.Notes))
	for _, n := range r.state.Notes {
		notes = append(notes, r.place(n))
	}
	slices.SortStableFunc(notes, func(x, y placedNote) int {
		return cmp.Or(cmp.Compare(x.Path, y.Path), cmp.Compare(x.last(), y.last()))
	})
	var out []string
	for _, n := range notes {
		out = append(out, a.styles.muted.Render(clipLeft(n.Path+" · "+n.where(), w)))
		for _, l := range wrapIn(a.styles.body, n.Body, max(w-2, 16)) {
			out = append(out, "  "+l)
		}
	}
	return out
}
