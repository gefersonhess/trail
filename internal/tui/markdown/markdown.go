// Package markdown lays out GitHub-flavoured markdown as styled terminal rows.
package markdown

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Styles are the theme's colors for each element. Each one should share the
// body's background, so a span never leaves a hole in it.
type Styles struct {
	Body, Heading, Muted, Faint, Code, CodeBlock, Link, Rule lipgloss.Style
}

var parser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()

// linkShown is how much of a link's address shows after its text; the
// hyperlink itself carries all of it.
const linkShown = 40

// Render lays out GitHub-flavoured markdown as rows at most w cells wide.
func Render(src string, w int, st Styles, opt Options) []string {
	w = max(w, 1)
	source := []byte(src)
	doc := parser.Parse(text.NewReader(source))
	r := renderer{src: source, st: st, opt: opt}
	return r.blocks(doc, w)
}

// Options are what a caller lays out itself.
type Options struct {
	// Image lays out an image that stands alone in a paragraph as rows w
	// cells wide. ok false draws its alt text instead.
	Image func(dest, alt string, w int) (rows []string, ok bool)
	// Diagram lays out a mermaid block's source as rows. No rows draws it as
	// text instead, or, where text can't, shows its code and why.
	Diagram func(src string, w int) (rows []string, why string)
}

// Block is a top-level block, or one item of a top-level list, as rows. From
// and To are the 1-based source lines it spans, and Lines the source line
// each row stands for: a code block's own line, the block's first line
// otherwise. Gap says a blank row goes before it.
type Block struct {
	From, To int
	Rows     []string
	Lines    []int
	Gap      bool
}

// Blocks lays out markdown as Render does, cut into blocks that each know
// the source lines they come from.
func Blocks(src string, w int, st Styles, opt Options) []Block {
	w = max(w, 1)
	source := []byte(src)
	doc := parser.Parse(text.NewReader(source))
	r := renderer{src: source, st: st, opt: opt, starts: lineStarts(source)}
	out := []Block{}
	prevTo := 0
	add := func(n ast.Node, rows []string, gap bool) {
		if len(rows) == 0 {
			return
		}
		from, to, ok := r.span(n)
		if !ok {
			from = r.nextLine(prevTo + 1)
			to = from
		}
		prevTo = to
		out = append(out, Block{From: from, To: to, Rows: rows, Lines: r.rowLines(n, from, len(rows)), Gap: gap && len(out) > 0})
	}
	for c := doc.FirstChild(); c != nil; c = c.NextSibling() {
		l, ok := c.(*ast.List)
		if !ok {
			add(c, r.block(c, w), true)
			continue
		}
		item := l.FirstChild()
		for i, rows := range r.listItems(l, w) {
			add(item, rows, i == 0 || !l.IsTight)
			item = item.NextSibling()
		}
	}
	return out
}

type renderer struct {
	src    []byte
	st     Styles
	opt    Options
	starts []int
}

func lineStarts(src []byte) []int {
	starts := []int{0}
	for i, b := range src {
		if b == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// lineAt is the 1-based line the byte at off is on.
func (r *renderer) lineAt(off int) int {
	lo, hi := 0, len(r.starts)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if r.starts[mid] <= off {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo + 1
}

// nextLine is the first line from line on that isn't blank.
func (r *renderer) nextLine(line int) int {
	for l := line; l <= len(r.starts); l++ {
		end := len(r.src)
		if l < len(r.starts) {
			end = r.starts[l]
		}
		if strings.TrimSpace(string(r.src[r.starts[l-1]:end])) != "" {
			return l
		}
	}
	return line
}

// span is the first and last source line under n, from the text segments
// goldmark keeps; a thematic break keeps none.
func (r *renderer) span(n ast.Node) (int, int, bool) {
	lo, hi := -1, -1
	see := func(start, stop int) {
		if lo < 0 || start < lo {
			lo = start
		}
		if stop > hi {
			hi = stop
		}
	}
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if t, ok := c.(*ast.Text); ok {
			see(t.Segment.Start, t.Segment.Stop)
		}
		if c.Type() == ast.TypeBlock {
			lines := c.Lines()
			for i := range lines.Len() {
				s := lines.At(i)
				see(s.Start, s.Stop)
			}
		}
		return ast.WalkContinue, nil
	})
	if lo < 0 {
		return 0, 0, false
	}
	from, to := r.lineAt(lo), r.lineAt(max(hi-1, lo))
	if f, ok := n.(*ast.FencedCodeBlock); ok {
		if f.Lines().Len() > 0 {
			from--
		}
		to++
	}
	return max(from, 1), max(to, from), true
}

// rowLines gives each of a block's rows its source line.
func (r *renderer) rowLines(n ast.Node, from, rows int) []int {
	lines := make([]int, rows)
	step, first := 0, from
	switch c := n.(type) {
	case *ast.CodeBlock:
		step = 1
	case *ast.FencedCodeBlock:
		switch {
		case isMermaid(c, r.src):
		case isSuggestion(c, r.src):
			step = 1
		default:
			step, first = 1, from+1
		}
	}
	for i := range lines {
		lines[i] = first + step*i
	}
	return lines
}

// blocks lays out a container's children with a blank row between them.
func (r *renderer) blocks(n ast.Node, w int) []string {
	rows := []string{}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		b := r.block(c, w)
		if len(b) == 0 {
			continue
		}
		if len(rows) > 0 {
			rows = append(rows, "")
		}
		rows = append(rows, b...)
	}
	return rows
}

func (r *renderer) block(n ast.Node, w int) []string {
	switch n := n.(type) {
	case *ast.Heading:
		rows := r.inline(n, r.st.Heading, w)
		if n.Level <= 2 {
			rows = append(rows, r.st.Rule.Render(strings.Repeat("─", w)))
		}
		return rows
	case *ast.List:
		return r.list(n, w)
	case *ast.FencedCodeBlock:
		if isMermaid(n, r.src) {
			return r.diagram(n, w)
		}
		if isSuggestion(n, r.src) {
			return append([]string{r.st.Muted.Render("suggestion")}, r.code(n, w)...)
		}
		return r.code(n, w)
	case *ast.CodeBlock:
		return r.code(n, w)
	case *ast.Paragraph:
		if rows, ok := r.picture(n, w); ok {
			return rows
		}
	case *ast.Blockquote:
		bar := r.st.Rule.Render("│ ")
		inner := *r
		inner.st.Body = r.st.Muted
		rows := inner.blocks(n, max(w-2, 1))
		for i, row := range rows {
			rows[i] = bar + row
		}
		return rows
	case *ast.ThematicBreak:
		return []string{r.st.Rule.Render(strings.Repeat("─", w))}
	case *ast.HTMLBlock:
		return nil
	case *extast.Table:
		return r.table(n, w)
	}
	return r.inline(n, r.st.Body, w)
}

// table lines up a table's columns when they fit in w. When they don't, each
// row becomes "header: value" lines.
func (r *renderer) table(t *extast.Table, w int) []string {
	var cells [][]string
	rows := []ast.Node{}
	for row := t.FirstChild(); row != nil; row = row.NextSibling() {
		var line []string
		for c := row.FirstChild(); c != nil; c = c.NextSibling() {
			line = append(line, strings.Join(r.inline(c, r.st.Body, 1<<20), " "))
		}
		cells = append(cells, line)
		rows = append(rows, row)
	}
	if len(cells) == 0 {
		return nil
	}
	widths := make([]int, len(cells[0]))
	for _, line := range cells {
		for i, c := range line {
			if i < len(widths) {
				widths[i] = max(widths[i], ansi.StringWidth(c))
			}
		}
	}
	total := 3 * (len(widths) - 1)
	for _, cw := range widths {
		total += cw
	}
	if total > w {
		return r.tableEntries(rows, w)
	}
	sep := r.st.Rule.Render(" │ ")
	var out []string
	for ri, line := range cells {
		var b strings.Builder
		for i, cw := range widths {
			if i > 0 {
				b.WriteString(sep)
			}
			c := ""
			if i < len(line) {
				c = line[i]
			}
			if ri == 0 {
				c = r.st.Heading.Render(ansi.Strip(c))
			}
			pad := r.st.Body.Render(strings.Repeat(" ", cw-ansi.StringWidth(c)))
			if i < len(t.Alignments) && t.Alignments[i] == extast.AlignRight {
				b.WriteString(pad)
				b.WriteString(c)
			} else {
				b.WriteString(c)
				b.WriteString(pad)
			}
		}
		out = append(out, b.String())
		if ri == 0 {
			parts := make([]string, len(widths))
			for i, cw := range widths {
				parts[i] = strings.Repeat("─", cw)
			}
			out = append(out, r.st.Rule.Render(strings.Join(parts, "─┼─")))
		}
	}
	return out
}

// tableEntries lays a table out as one "header: value" entry per row, for a
// table too wide to line up.
func (r *renderer) tableEntries(rows []ast.Node, w int) []string {
	if len(rows) == 0 {
		return nil
	}
	var heads []string
	for c := rows[0].FirstChild(); c != nil; c = c.NextSibling() {
		heads = append(heads, plainText(c, r.src))
	}
	var out []string
	for _, row := range rows[1:] {
		if len(out) > 0 {
			out = append(out, "")
		}
		i := 0
		for c := row.FirstChild(); c != nil; c = c.NextSibling() {
			var words []word
			if i < len(heads) && heads[i] != "" {
				words = append(words, word{text: heads[i] + ":", style: r.st.Muted}, word{space: true})
			}
			r.collect(c, r.st.Body, "", &words)
			out = append(out, wrap(words, r.st.Body, w)...)
			i++
		}
	}
	return out
}

// isSuggestion reports whether f is code that GitHub offers in place of the
// lines a comment is on.
func isSuggestion(f *ast.FencedCodeBlock, src []byte) bool {
	return string(f.Language(src)) == "suggestion"
}

// code draws a code block's lines as they are, clipped rather than wrapped,
// on a band as wide as the row.
func (r *renderer) code(n ast.Node, w int) []string {
	lines := n.Lines()
	inner := max(w-2, 1)
	rows := make([]string, 0, lines.Len())
	for i := range lines.Len() {
		seg := lines.At(i)
		l := strings.TrimRight(string(seg.Value(r.src)), "\r\n")
		l = strings.ReplaceAll(l, "\t", "    ")
		l = ansi.Truncate(l, inner, "…")
		l += strings.Repeat(" ", inner-ansi.StringWidth(l))
		rows = append(rows, r.st.CodeBlock.Render("  "+l))
	}
	return rows
}

// list lays out each item behind its marker, with wrapped lines hanging
// under the item's text.
func (r *renderer) list(l *ast.List, w int) []string {
	var rows []string
	for _, item := range r.listItems(l, w) {
		if len(rows) > 0 && !l.IsTight {
			rows = append(rows, "")
		}
		rows = append(rows, item...)
	}
	return rows
}

// picture lays out a paragraph that is only an image through the caller's
// Image, when it has one.
func (r *renderer) picture(p *ast.Paragraph, w int) ([]string, bool) {
	if r.opt.Image == nil {
		return nil, false
	}
	var img *ast.Image
	for c := p.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Image:
			if img != nil {
				return nil, false
			}
			img = c
		case *ast.Text:
			if strings.TrimSpace(string(c.Value(r.src))) != "" {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	if img == nil {
		return nil, false
	}
	return r.opt.Image(string(img.Destination), plainText(img, r.src), w)
}

// listItems lays out each item of a list behind its marker, with wrapped
// lines hanging under the item's text.
func (r *renderer) listItems(l *ast.List, w int) [][]string {
	var items [][]string
	num := l.Start
	for item := l.FirstChild(); item != nil; item = item.NextSibling() {
		marker := "• "
		if l.IsOrdered() {
			marker = strconv.Itoa(num) + ". "
			num++
		}
		if box, ok := taskBox(item); ok {
			marker = "☐ "
			if box.IsChecked {
				marker = "☑ "
			}
		}
		indent := ansi.StringWidth(marker)
		var body []string
		for c := item.FirstChild(); c != nil; c = c.NextSibling() {
			if len(body) > 0 && !l.IsTight {
				body = append(body, "")
			}
			body = append(body, r.block(c, max(w-indent, 1))...)
		}
		pad := r.st.Body.Render(strings.Repeat(" ", indent))
		rows := make([]string, 0, max(len(body), 1))
		for i, b := range body {
			switch {
			case i == 0:
				rows = append(rows, r.st.Muted.Render(marker)+b)
			case b == "":
				rows = append(rows, "")
			default:
				rows = append(rows, pad+b)
			}
		}
		if len(body) == 0 {
			rows = append(rows, r.st.Muted.Render(marker))
		}
		items = append(items, rows)
	}
	return items
}

// taskBox finds the checkbox a task-list item starts with.
func taskBox(item ast.Node) (*extast.TaskCheckBox, bool) {
	first := item.FirstChild()
	if first == nil {
		return nil, false
	}
	box, ok := first.FirstChild().(*extast.TaskCheckBox)
	return box, ok
}

// word is a run of text with no spaces, drawn in one style; a nil-text word
// with brk set ends the line.
type word struct {
	text  string
	style lipgloss.Style
	link  string
	space bool
	brk   bool
}

// inline lays out a block's inline children as wrapped rows.
func (r *renderer) inline(n ast.Node, base lipgloss.Style, w int) []string {
	var words []word
	r.collect(n, base, "", &words)
	return wrap(words, base, w)
}

func (r *renderer) collect(n ast.Node, style lipgloss.Style, link string, out *[]word) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			addText(out, unescape(c.Value(r.src)), style, link)
			if c.HardLineBreak() || c.SoftLineBreak() {
				*out = append(*out, word{brk: true})
			}
		case *ast.String:
			addText(out, unescape(c.Value), style, link)
		case *ast.CodeSpan:
			var b strings.Builder
			for t := c.FirstChild(); t != nil; t = t.NextSibling() {
				if t, ok := t.(*ast.Text); ok {
					b.WriteString(strings.ReplaceAll(string(t.Value(r.src)), "\n", " "))
				}
			}
			addText(out, b.String(), r.st.Code, link)
		case *ast.Emphasis:
			if c.Level >= 2 {
				r.collect(c, style.Bold(true), link, out)
			} else {
				r.collect(c, style.Italic(true), link, out)
			}
		case *extast.Strikethrough:
			r.collect(c, r.st.Faint.Strikethrough(true), link, out)
		case *ast.Link:
			dest := string(c.Destination)
			r.collect(c, r.st.Link, dest, out)
			if dest != "" && dest != plainText(c, r.src) {
				shown := ansi.Truncate(dest, linkShown, "…")
				*out = append(*out, word{space: true}, word{text: "(" + shown + ")", style: r.st.Faint, link: dest})
			}
		case *ast.AutoLink:
			url := string(c.URL(r.src))
			addText(out, string(c.Label(r.src)), r.st.Link, url)
		case *ast.Image:
			alt := plainText(c, r.src)
			if alt == "" {
				alt = "image"
			}
			addText(out, "["+alt+"]", r.st.Muted, string(c.Destination))
		case *ast.RawHTML, *extast.TaskCheckBox:
		default:
			r.collect(c, style, link, out)
		}
	}
}

func unescape(b []byte) string {
	return string(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(b))))
}

// plainText is a node's text with its markup removed.
func plainText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch c := c.(type) {
		case *ast.Text:
			b.Write(c.Value(src))
		case *ast.String:
			b.Write(c.Value)
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// addText splits text into words, keeping where the spaces fall.
func addText(out *[]word, s string, style lipgloss.Style, link string) {
	for i, f := range strings.Split(s, " ") {
		if i > 0 {
			*out = append(*out, word{space: true})
		}
		if f != "" {
			*out = append(*out, word{text: f, style: style, link: link})
		}
	}
}

// wrap lays words out in rows at most w cells wide. Words with no space
// between them stay together, and a word wider than a row is cut. Runs in
// one style render as one span, so a row's plain text stays searchable.
func wrap(words []word, base lipgloss.Style, w int) []string {
	var rows []string
	var line rowBuilder
	flush := func() {
		rows = append(rows, line.String())
		line = rowBuilder{}
	}
	pendingSpace := false
	for i := 0; i < len(words); {
		wd := words[i]
		switch {
		case wd.brk:
			flush()
			pendingSpace = false
			i++
			continue
		case wd.space:
			pendingSpace = line.width > 0
			i++
			continue
		}
		j := i
		groupW := 0
		for j < len(words) && !words[j].space && !words[j].brk {
			groupW += ansi.StringWidth(words[j].text)
			j++
		}
		if pendingSpace && line.width+1+groupW > w {
			flush()
		} else if pendingSpace {
			line.add(base, " ", gapLink(&line, words[i]))
		}
		pendingSpace = false
		for _, g := range words[i:j] {
			for g.text != "" {
				part := ansi.Truncate(g.text, w-line.width, "")
				if part == "" && line.width > 0 {
					flush()
					continue
				}
				if part == "" {
					_, size := utf8.DecodeRuneInString(g.text)
					part = g.text[:size]
				}
				g.text = g.text[len(part):]
				line.add(g.style, part, g.link)
			}
		}
		i = j
	}
	if line.width > 0 {
		flush()
	}
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	return rows
}

// gapLink keeps the space inside a link when the words on both sides of it
// belong to the same link.
func gapLink(line *rowBuilder, next word) string {
	if line.link != "" && line.link == next.link {
		return next.link
	}
	return ""
}

// rowBuilder joins text into a row, rendering each run of one style and link
// as one span.
type rowBuilder struct {
	out   strings.Builder
	run   strings.Builder
	style lipgloss.Style
	link  string
	width int
}

func (b *rowBuilder) add(style lipgloss.Style, s, link string) {
	if b.run.Len() > 0 && (link != b.link || !sameStyle(style, b.style)) {
		b.end()
	}
	b.style, b.link = style, link
	b.run.WriteString(s)
	b.width += ansi.StringWidth(s)
}

func (b *rowBuilder) end() {
	if b.run.Len() == 0 {
		return
	}
	b.out.WriteString(span(b.style, b.run.String(), b.link))
	b.run.Reset()
}

func (b *rowBuilder) String() string {
	b.end()
	return b.out.String()
}

// sameStyle reports whether two styles draw text the same way.
func sameStyle(a, b lipgloss.Style) bool {
	return a.Render("x") == b.Render("x")
}

func span(style lipgloss.Style, s, link string) string {
	out := style.Render(s)
	if link != "" {
		out = ansi.SetHyperlink(link) + out + ansi.ResetHyperlink()
	}
	return out
}
