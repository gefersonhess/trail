package tui

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // registers GIF for image.Decode
	_ "image/jpeg" // registers JPEG for image.Decode
	"image/png"
	"math"
	"net/url"
	"path"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/tui/markdown"
)

// mdGutter is the width renderLine's line numbers and marks take before a
// rendered row.
const mdGutter = 13

// mdRow is one rendered row in each of the ways the diff draws a line.
type mdRow struct {
	body, cursor, sel string
}

func (m *mdRow) on(cursor, selected bool) string {
	switch {
	case selected:
		return m.sel
	case cursor:
		return m.cursor
	}
	return m.body
}

func isMarkdown(file string) bool {
	switch strings.ToLower(path.Ext(file)) {
	case ".md", ".markdown", ".mdx":
		return true
	}
	return false
}

// rendered reports whether the current step shows its file as rendered
// Markdown: a file step of a Markdown file, unless p switched to source.
func (r *review) rendered(a *App) bool {
	st := r.pv.current()
	return st.node == nil && isMarkdown(st.file) && a.renderMarkdown() != r.mdSource
}

// mdLayout is a version of a file laid out in each way a row is drawn.
type mdLayout [3][]markdown.Block

func (r *review) layoutMarkdown(a *App, file string, side protocol.Side, text []string, w int) mdLayout {
	s := &a.styles
	src := strings.Join(text, "\n")
	removed := side == protocol.SideBase
	var out mdLayout
	for i, base := range []lipgloss.Style{s.body, s.cursor, s.selected} {
		out[i] = markdown.Blocks(src, w, mdStylesOn(base, s.p, removed), markdown.Options{
			Image:   r.mdImage(a, file, side, base),
			Diagram: func(src string, w int) ([]string, string) { return s.diagrams.rows(*s, base, src, w) },
		})
	}
	return out
}

// renderedLines lays a Markdown file out rendered, w cells wide. Unchanged
// blocks show once. A changed block shows as its old version, faded red
// with -, over its new one with +; a removed block shows where it was. Each
// row is a diff line on the source line it came from, so comments, hunks
// and seen marks work as they do on source.
func (r *review) renderedLines(a *App, file string, doc *diffDoc, w int) []diffLine {
	newL := r.layoutMarkdown(a, file, protocol.SideHead, doc.newText, w)
	oldL := r.layoutMarkdown(a, file, protocol.SideBase, doc.oldText, w)
	newBlocks, oldBlocks := newL[0], oldL[0]

	added, deleted := map[int]bool{}, map[int]bool{}
	for _, l := range doc.lines {
		switch l.kind {
		case lineAdd:
			added[l.new] = true
		case lineDel:
			deleted[l.old] = true
		case lineSame, lineUnset, lineFold:
		}
	}
	newOf, oldOf := blockOf(newBlocks), blockOf(oldBlocks)
	touched := func(b markdown.Block, set map[int]bool) bool {
		for l := b.From; l <= b.To; l++ {
			if set[l] {
				return true
			}
		}
		return false
	}

	// An old block that shares an unchanged line with a new block is that
	// block's old version and shows right before it.
	before := map[int][]int{}
	partnered := map[int]bool{}
	for ob, b := range oldBlocks {
		if !touched(b, deleted) {
			continue
		}
		for l := b.From; l <= b.To; l++ {
			row, ok := doc.oldRow[l]
			if !ok || row >= len(doc.rows) || doc.rows[row].New == 0 {
				continue
			}
			if nb, ok := newOf[doc.rows[row].New]; ok {
				before[nb] = append(before[nb], ob)
				partnered[ob] = true
				break
			}
		}
	}

	hunks := r.files[file].Hunks
	var out []diffLine
	emittedNew, emittedOld := map[int]bool{}, map[int]bool{}
	emitOld := func(ob int) {
		if emittedOld[ob] {
			return
		}
		emittedOld[ob] = true
		b := oldBlocks[ob]
		first := firstIn(b, deleted)
		ids := r.hunksOver(hunks, b, true)
		out = appendBlock(out, oldL, ob, func(line int, exact bool) diffLine {
			if !exact {
				line = first
			}
			return diffLine{kind: lineDel, old: line, text: at(doc.oldText, line), changed: true, hunks: ids}
		})
	}
	emitNew := func(nb int) {
		if emittedNew[nb] {
			return
		}
		emittedNew[nb] = true
		for _, ob := range before[nb] {
			emitOld(ob)
		}
		b := newBlocks[nb]
		changed := touched(b, added) || len(before[nb]) > 0
		first := firstIn(b, added)
		var ids []string
		if changed {
			ids = r.hunksOver(hunks, b, false)
		}
		out = appendBlock(out, newL, nb, func(line int, exact bool) diffLine {
			if !changed {
				old := 0
				if row, ok := doc.newRow[line]; ok && row < len(doc.rows) {
					old = doc.rows[row].Old
				}
				return diffLine{kind: lineSame, old: old, new: line, text: at(doc.newText, line)}
			}
			if !exact {
				line = first
			}
			return diffLine{kind: lineAdd, new: line, text: at(doc.newText, line), changed: true, hunks: ids}
		})
	}
	for _, l := range doc.lines {
		switch l.kind {
		case lineDel:
			if ob, ok := oldOf[l.old]; ok && !partnered[ob] && touched(oldBlocks[ob], deleted) {
				emitOld(ob)
			}
		case lineSame, lineAdd, lineUnset, lineFold:
			if nb, ok := newOf[l.new]; ok {
				emitNew(nb)
			}
		}
	}
	return out
}

// blockOf maps each source line to the block it is in.
func blockOf(blocks []markdown.Block) map[int]int {
	m := map[int]int{}
	for i, b := range blocks {
		for l := b.From; l <= b.To; l++ {
			if _, ok := m[l]; !ok {
				m[l] = i
			}
		}
	}
	return m
}

// firstIn is the block's first line in set, or its first line.
func firstIn(b markdown.Block, set map[int]bool) int {
	for l := b.From; l <= b.To; l++ {
		if set[l] {
			return l
		}
	}
	return b.From
}

// hunksOver are the hunks whose old or new lines meet the block's.
func (r *review) hunksOver(ids []string, b markdown.Block, old bool) []string {
	var out []string
	for _, id := range ids {
		h, ok := r.hunks[id]
		if !ok {
			continue
		}
		span := h.New
		if old {
			span = h.Old
		}
		if span.Start <= b.To && span.Start+max(span.Count, 1)-1 >= b.From {
			out = append(out, id)
		}
	}
	return out
}

// appendBlock adds block i's rows, as line makes each from its source line
// and whether the row has a line of its own (a code block's) or stands for
// the whole block, after a blank row when the block asks for one.
func appendBlock(out []diffLine, l mdLayout, i int, line func(src int, exact bool) diffLine) []diffLine {
	if i >= len(l[0]) || i >= len(l[1]) || i >= len(l[2]) {
		return out
	}
	b := l[0][i]
	exact := len(b.Lines) > 1 && b.Lines[len(b.Lines)-1] != b.Lines[0]
	if b.Gap && len(out) > 0 {
		gap := out[len(out)-1]
		gap.md, gap.cont, gap.more, gap.changed, gap.hunks = &mdRow{}, true, true, false, nil
		out = append(out, gap)
	}
	start := len(out)
	for k, src := range b.Lines {
		if k >= len(b.Rows) || k >= len(l[1][i].Rows) || k >= len(l[2][i].Rows) {
			break
		}
		d := line(src, exact)
		d.md = &mdRow{body: b.Rows[k], cursor: l[1][i].Rows[k], sel: l[2][i].Rows[k]}
		out = append(out, d)
	}
	rows := out[start:]
	for k := range rows {
		rows[k].cont = k > 0 && sideLine(rows[k]) == sideLine(rows[k-1])
		rows[k].more = k+1 < len(rows) && sideLine(rows[k]) == sideLine(rows[k+1])
	}
	return out
}

func sideLine(l diffLine) int {
	if l.kind == lineDel {
		return l.old
	}
	return l.new
}

// pictureKey is an image at a side of the review.
type pictureKey struct {
	side protocol.Side
	path string
}

// picture is an image sent to the terminal, or why it isn't drawn.
type picture struct {
	id         uint32
	cols, rows int
	why        string
}

type pictureMsg struct {
	key        pictureKey
	png        []byte
	cols, rows int
	err        error
}

// pictureSource is the repository path an image's address in a Markdown
// file names, as GitHub reads it: from the file's folder, or from the root
// with a leading /. remote is the host of an address on another server,
// which is never fetched: loading it would tell that server who reviews
// the change and when.
func pictureSource(file, dest string) (src, remote string, ok bool) {
	if u, err := url.Parse(dest); err == nil && (u.Scheme != "" || u.Host != "") {
		return "", cmp.Or(u.Host, u.Scheme), false
	}
	if strings.HasPrefix(dest, "//") || strings.Contains(dest, "\\") {
		return "", "another server", false
	}
	if i := strings.IndexAny(dest, "?#"); i >= 0 {
		dest = dest[:i]
	}
	if d, err := url.PathUnescape(dest); err == nil {
		dest = d
	}
	if strings.HasPrefix(dest, "/") {
		src = path.Clean(strings.TrimLeft(dest, "/"))
	} else {
		src = path.Clean(path.Join(path.Dir(file), dest))
	}
	if src == "." || src == ".." || strings.HasPrefix(src, "../") {
		return "", "", false
	}
	return src, "", true
}

// mdImage draws the images of a Markdown file at a side through the
// terminal's graphics, or a line naming each and why it isn't drawn. With
// no graphics the renderer writes the alt text.
func (r *review) mdImage(a *App, file string, side protocol.Side, base lipgloss.Style) func(dest, alt string, w int) ([]string, bool) {
	if a.diagrams.out == nil {
		return func(dest, _ string, _ int) ([]string, bool) {
			if _, _, ok := pictureSource(file, dest); ok {
				a.diagrams.miss()
			}
			return nil, false
		}
	}
	return func(dest, alt string, w int) ([]string, bool) {
		note := func(why string) ([]string, bool) {
			line := ansi.Truncate("▣ "+cmp.Or(alt, "image")+" · "+why, w, "…")
			return []string{base.Foreground(a.styles.p.Muted).Render(line)}, true
		}
		src, remote, ok := pictureSource(file, dest)
		switch {
		case !ok && remote != "":
			return note(remote + ", not loaded")
		case !ok:
			return note("outside the repository")
		}
		p, ok := r.pictures[pictureKey{side: side, path: src}]
		switch {
		case !ok:
			return note("loading")
		case p.why != "":
			return note(p.why)
		}
		return placeholders(p.id, min(p.cols, w), p.rows), true
	}
}

// pictureMaxCols is the most columns an image takes, and cellWidth a cell's
// width in pixels.
const (
	pictureMaxCols = 80
	cellWidth      = 8
)

// loadPictures asks the server for the images a Markdown file shows at
// either side, once each.
func (r *review) loadPictures(a *App, file string) tea.Cmd {
	doc := r.diffs[file]
	if a.diagrams.out == nil || doc == nil || !isMarkdown(file) || r.opened == nil {
		return nil
	}
	if r.pictures == nil {
		r.pictures = map[pictureKey]*picture{}
	}
	aspect := a.diagrams.out.aspect()
	avail := min(max(cmp.Or(r.pv.mdWidth, mdDefaultWidth), 10), pictureMaxCols)
	id := r.opened.Review
	var cmds []tea.Cmd
	for _, side := range []protocol.Side{protocol.SideBase, protocol.SideHead} {
		text := doc.oldText
		if side == protocol.SideHead {
			text = doc.newText
		}
		var keys []pictureKey
		record := func(dest, _ string, _ int) ([]string, bool) {
			if src, _, ok := pictureSource(file, dest); ok {
				keys = append(keys, pictureKey{side: side, path: src})
			}
			return nil, false
		}
		markdown.Blocks(strings.Join(text, "\n"), mdDefaultWidth, markdown.Styles{}, markdown.Options{Image: record})
		for _, k := range keys {
			if _, ok := r.pictures[k]; ok {
				continue
			}
			r.pictures[k] = &picture{why: "loading"}
			cmds = append(cmds, a.do(func(ctx context.Context) tea.Msg {
				var res protocol.ImageResult
				if err := a.request(ctx, protocol.MethodReviewImage, map[string]any{"review": id, "side": k.side, "path": k.path}, &res); err != nil {
					return pictureMsg{key: k, err: err}
				}
				png, cols, rows, err := fitPicture(res, avail, aspect)
				return pictureMsg{key: k, png: png, cols: cols, rows: rows, err: err}
			}))
		}
	}
	return tea.Batch(cmds...)
}

// fitPicture makes an image a PNG, as the protocol takes it, and sizes it
// to fit avail columns.
func fitPicture(res protocol.ImageResult, avail int, aspect float64) ([]byte, int, int, error) {
	if res.Width <= 0 || res.Height <= 0 {
		return nil, 0, 0, errors.New("an image with no pixels")
	}
	data := res.Data
	if res.Format != "png" {
		img, _, err := image.Decode(bytes.NewReader(res.Data))
		if err != nil {
			return nil, 0, 0, fmt.Errorf("decoding the image: %w", err)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return nil, 0, 0, fmt.Errorf("encoding the image: %w", err)
		}
		data = buf.Bytes()
	}
	cols, rows := fit(res.Width, res.Height, avail, maxImageRows, aspect)
	return data, cols, rows, nil
}

// fit sizes a picture of width×height pixels to at most avail columns and
// maxRows rows of cells aspect times as high as wide, never stretched past
// one cell per cellWidth pixels.
func fit(width, height, avail, maxRows int, aspect float64) (cols, rows int) {
	cols = max(min(avail, (width+cellWidth-1)/cellWidth), 1)
	rows = max(int(math.Round(float64(cols*height)/(float64(width)*aspect))), 1)
	if rows > maxRows {
		rows = maxRows
		cols = max(min(avail, int(float64(rows*width)*aspect/float64(height))), 1)
	}
	return cols, rows
}

func (r *review) gotPicture(a *App, msg pictureMsg) tea.Cmd {
	if r.pictures == nil {
		r.pictures = map[pictureKey]*picture{}
	}
	if msg.err != nil {
		r.pictures[msg.key] = &picture{why: errorText(msg.err)}
	} else if _, onPage := a.diagrams.out.(*pagePictures); onPage && len(msg.png) > maxPagePicture {
		r.pictures[msg.key] = &picture{why: "too large to show here"}
	} else if a.diagrams.out != nil {
		id := a.diagrams.out.send(msg.png, msg.cols, msg.rows)
		r.pictures[msg.key] = &picture{id: id, cols: msg.cols, rows: msg.rows}
	}
	r.imagesLoaded++
	return nil
}
