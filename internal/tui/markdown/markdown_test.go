package markdown_test

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/tui/markdown"
)

func TestMain(m *testing.M) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	os.Exit(m.Run())
}

func testStyles() markdown.Styles {
	body := lipgloss.NewStyle().Background(lipgloss.Color("#002b36")).Foreground(lipgloss.Color("#839496"))
	return markdown.Styles{
		Body:      body,
		Heading:   body.Bold(true),
		Muted:     body.Foreground(lipgloss.Color("#586e75")),
		Faint:     body.Foreground(lipgloss.Color("#4a5a60")),
		Code:      body.Foreground(lipgloss.Color("#b58900")),
		CodeBlock: body.Background(lipgloss.Color("#073642")),
		Link:      body.Foreground(lipgloss.Color("#268bd2")).Underline(true),
		Rule:      body.Foreground(lipgloss.Color("#073642")),
	}
}

func plain(rows []string) string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = ansi.Strip(r)
	}
	return strings.Join(out, "\n")
}

func TestRender_Inline(t *testing.T) {
	t.Parallel()
	st := testStyles()
	tests := []struct {
		name  string
		src   string
		want  []string
		plain string
	}{
		{name: "code span", src: "run `go test` now", want: []string{st.Code.Render("go"), st.Code.Render("test")}, plain: "run go test now"},
		{name: "bold", src: "a **big** b", want: []string{st.Body.Bold(true).Render("big")}, plain: "a big b"},
		{name: "italic", src: "a *soft* b", want: []string{st.Body.Italic(true).Render("soft")}, plain: "a soft b"},
		{name: "strikethrough", src: "a ~~gone~~ b", want: []string{st.Faint.Strikethrough(true).Render("gone")}, plain: "a gone b"},
		{
			name:  "a link is a hyperlink with its address after it",
			src:   "see [the docs](https://x.dev/d)",
			want:  []string{ansi.SetHyperlink("https://x.dev/d") + st.Link.Render("docs") + ansi.ResetHyperlink()},
			plain: "see the docs (https://x.dev/d)",
		},
		{
			name:  "an autolink shows its address once",
			src:   "at https://x.dev ok",
			want:  []string{ansi.SetHyperlink("https://x.dev") + st.Link.Render("https://x.dev") + ansi.ResetHyperlink()},
			plain: "at https://x.dev ok",
		},
		{name: "escapes and entities resolve", src: `a \*b\* &amp; c`, plain: "a *b* & c"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out := strings.Join(markdown.Render(tt.src, 80, st, markdown.Options{}), "\n")
			for _, w := range tt.want {
				assert.Contains(t, out, w)
			}
			assert.Equal(t, tt.plain, ansi.Strip(out))
		})
	}
}

func TestRender_Layout(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		w    int
		want string
	}{
		{
			name: "a paragraph wraps to the width",
			src:  "one two three four five six",
			w:    12,
			want: "one two\nthree four\nfive six",
		},
		{
			name: "a word wider than the row is cut, whole runes at a time",
			src:  "äääääää 日本語",
			w:    3,
			want: "äää\näää\nä\n日\n本\n語",
		},
		{
			name: "a suggestion says it is one",
			src:  "why not\n\n```suggestion\n\tx := 1\n```",
			w:    14,
			want: "why not\n\nsuggestion\n      x := 1  ",
		},
		{
			name: "empty input has no rows",
			src:  "  \n\n",
			w:    10,
			want: "",
		},
		{
			name: "a single newline stays a line break, as on GitHub",
			src:  "first line\nsecond line\n\nnext paragraph",
			w:    40,
			want: "first line\nsecond line\n\nnext paragraph",
		},
		{
			name: "headings",
			src:  "# Title\n\n### Smaller\ntext",
			w:    10,
			want: "Title\n──────────\n\nSmaller\n\ntext",
		},
		{
			name: "a bullet list hangs its wrapped lines",
			src:  "- one two three\n- four\n  - nested",
			w:    10,
			want: "• one two\n  three\n• four\n  • nested",
		},
		{
			name: "an ordered list counts from its start",
			src:  "3. a\n4. b",
			w:    10,
			want: "3. a\n4. b",
		},
		{
			name: "a task list shows its boxes",
			src:  "- [ ] todo\n- [x] done",
			w:    20,
			want: "☐ todo\n☑ done",
		},
		{
			name: "a loose list keeps a blank row between items",
			src:  "- a\n\n- b",
			w:    10,
			want: "• a\n\n• b",
		},
		{
			name: "a fenced code block keeps its lines and clips them",
			src:  "```go\nfunc main() { println(1) }\n\tx\n```",
			w:    16,
			want: "  func main() {…\n      x         ",
		},
		{
			name: "a blockquote marks each row",
			src:  "> quoted words here",
			w:    10,
			want: "│ quoted\n│ words\n│ here",
		},
		{
			name: "a thematic break spans the width",
			src:  "a\n\n---\n\nb",
			w:    5,
			want: "a\n\n─────\n\nb",
		},
		{
			name: "html and template comments are dropped",
			src:  "<!-- describe your change -->\n\nkept <b>bold</b>\n\n<details>\nhidden\n</details>",
			w:    20,
			want: "kept bold",
		},
		{
			name: "a table lines up its columns",
			src:  "| name | n |\n| --- | --: |\n| alpha | 1 |\n| b | 22 |",
			w:    20,
			want: "name  │  n\n──────┼───\nalpha │  1\nb     │ 22",
		},
		{
			name: "a table too wide for the row becomes one entry per row",
			src:  "| name | description |\n| --- | --- |\n| alpha | the first letter |\n| beta | the second |",
			w:    20,
			want: "name: alpha\ndescription: the\nfirst letter\n\nname: beta\ndescription: the\nsecond",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rows := markdown.Render(tt.src, tt.w, testStyles(), markdown.Options{})
			assert.Equal(t, tt.want, plain(rows))
			for _, r := range rows {
				assert.LessOrEqual(t, ansi.StringWidth(r), tt.w, "row %q", ansi.Strip(r))
			}
		})
	}
}

func TestRender_Golden(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("testdata/pull-request.md")
	require.NoError(t, err)
	for _, w := range []int{80, 36} {
		t.Run(strconv.Itoa(w), func(t *testing.T) {
			t.Parallel()
			rows := markdown.Render(string(src), w, testStyles(), markdown.Options{})
			for _, r := range rows {
				assert.LessOrEqual(t, ansi.StringWidth(r), w, "row %q", ansi.Strip(r))
			}
			golden.RequireEqual(t, []byte(strings.Join(rows, "\n")))
		})
	}
}

func TestBlocks(t *testing.T) {
	t.Parallel()
	src := "# Title\n\nSome *text*\nhere.\n\n- one\n- two\n\n```go\nfunc a() {}\nb()\n```\n\n---\n\n![logo](img/a.png)\n"
	picture := func(dest, alt string, _ int) ([]string, bool) { return []string{"<" + alt + " " + dest + ">"}, true }
	blocks := markdown.Blocks(src, 40, testStyles(), markdown.Options{Image: picture})

	type block struct {
		From, To int
		Lines    []int
		Text     string
		Gap      bool
	}
	got := make([]block, len(blocks))
	for i, b := range blocks {
		got[i] = block{From: b.From, To: b.To, Lines: b.Lines, Text: plain(b.Rows), Gap: b.Gap}
	}
	assert.Equal(t, []block{
		{From: 1, To: 1, Lines: []int{1, 1}, Text: "Title\n" + strings.Repeat("─", 40)},
		{From: 3, To: 4, Lines: []int{3, 3}, Text: "Some text\nhere.", Gap: true},
		{From: 6, To: 6, Lines: []int{6}, Text: "• one", Gap: true},
		{From: 7, To: 7, Lines: []int{7}, Text: "• two"},
		{From: 9, To: 12, Lines: []int{10, 11}, Text: "  func a() {}" + strings.Repeat(" ", 27) + "\n  b()" + strings.Repeat(" ", 35), Gap: true},
		{From: 14, To: 14, Lines: []int{14}, Text: strings.Repeat("─", 40), Gap: true},
		{From: 16, To: 16, Lines: []int{16}, Text: "<logo img/a.png>", Gap: true},
	}, got)
}

func TestBlocks_LooseListItemsKeepTheirGap(t *testing.T) {
	t.Parallel()
	blocks := markdown.Blocks("- one\n\n- two\n", 40, testStyles(), markdown.Options{})
	require.Len(t, blocks, 2)
	assert.True(t, blocks[1].Gap)
}

func TestRender_Mermaid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "a flowchart is drawn as boxes",
			src:  "```mermaid\ngraph LR\nOrder --> Ship\n```\n",
			want: []string{"│ Order ├", "►│ Ship │"},
		},
		{
			name: "a sequence diagram is drawn",
			src:  "```mermaid\nsequenceDiagram\nAlice->>Bob: hi\n```\n",
			want: []string{"Alice", "Bob", "hi"},
		},
		{
			name: "a diagram it can't draw shows its code and why",
			src:  "```mermaid\npie title Pets\n\"Dogs\" : 3\n```\n",
			want: []string{"pie title Pets", "mermaid not drawn: this type needs images"},
		},
		{
			name: "an unknown direction shows its code instead of crashing",
			src:  "```mermaid\ngraph XY\nA --> B\n```\n",
			want: []string{"graph XY", "mermaid not drawn:"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out := plain(markdown.Render(tt.src, 60, testStyles(), markdown.Options{}))
			for _, w := range tt.want {
				assert.Contains(t, out, w)
			}
			for _, row := range strings.Split(out, "\n") {
				assert.LessOrEqual(t, ansi.StringWidth(row), 60, row)
			}
		})
	}
}

func TestRender_ImagesWithoutOptionsAreAltText(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "[logo]", plain(markdown.Render("![logo](a.png)", 40, testStyles(), markdown.Options{})))
}

// TestRender_DiagramOption checks that a caller's drawing takes a diagram's
// place, and that its reason shows only when text can't draw it either.
func TestRender_DiagramOption(t *testing.T) {
	t.Parallel()
	const pie, chart = "```mermaid\npie\n\"Dogs\" : 3\n```\n", "```mermaid\ngraph LR\nOrder --> Ship\n```\n"
	tests := []struct {
		name, src string
		rows      []string
		why       string
		want      []string
		absent    []string
	}{
		{name: "drawn", src: pie, rows: []string{"PICTURE"}, want: []string{"PICTURE"}, absent: []string{"Dogs"}},
		{name: "refused, and text can't", src: pie, why: "it is too big", want: []string{"Dogs", "mermaid not drawn: it is too big"}},
		{name: "refused, but text can", src: chart, why: "it is too big", want: []string{"│ Order ├"}, absent: []string{"too big"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var asked string
			out := plain(markdown.Render(tt.src, 60, testStyles(), markdown.Options{Diagram: func(src string, w int) ([]string, string) {
				asked = src
				assert.Equal(t, 60, w)
				return tt.rows, tt.why
			}}))
			assert.Equal(t, strings.TrimSuffix(strings.TrimPrefix(tt.src, "```mermaid\n"), "```\n"), asked)
			for _, w := range tt.want {
				assert.Contains(t, out, w)
			}
			for _, a := range tt.absent {
				assert.NotContains(t, out, a)
			}
		})
	}
}
