# Render markdown in the TUI

## Goal

The PR description, comment bodies and AI text render as GitHub-flavoured
markdown in the terminal, not as raw source. Today every surface calls
`wrapIn(style, text, w)` (`internal/tui/pathview.go:1063`), which only wraps.

## Decisions

- **The renderer is our own, built on goldmark** (`github.com/yuin/goldmark`,
  with the GFM extension). We don't use glamour: it brings its own styling and
  margins, and it would need a bridge from our themes.
- **It goes in its own package, `internal/tui/markdown`**, with an exported
  `Render`. The repo's black-box rule means tests use exported APIs only, and
  `internal/tui` has no `export_test.go` seam. A subpackage gives us
  `package markdown_test` golden tests without driving the whole app. It sits
  under `internal/tui/**`, so the existing depguard `tui` rule covers it. It
  imports only lipgloss, x/ansi and goldmark.
- **AI prose is rendered as it comes back.** No prompt change in `ai.go`.
- **v1 elements:** headings, emphasis, strikethrough, inline code, bullet,
  ordered and task lists, fenced code, blockquotes, tables, links as OSC 8
  hyperlinks, and raw HTML dropped (including `<!-- -->` template comments).

## API

```go
package markdown

// Styles are the theme's colors for each element; every style shares the
// body background so spans never leave holes in it.
type Styles struct {
	Body, Heading, Muted, Faint, Code, CodeBlock, Quote, Link, Rule lipgloss.Style
}

// Render lays out GitHub-flavoured markdown as rows at most w cells wide.
func Render(src string, w int, st Styles) []string
```

Its output is the same `[]string` that `wrapIn` returns, so a call site
changes only the function it calls.

## Steps

1. Add goldmark to `go.mod` (`go get github.com/yuin/goldmark`). Confirm
   `go mod tidy -diff` and govulncheck stay clean.
2. Write the failing golden tests first, in
   `internal/tui/markdown/markdown_test.go`: a table of named subtests, one per
   element, at widths 80 and 30, plus one real PR template body (headings, an
   HTML comment, a task list, a table). Use `golden.RequireEqual` and run
   `TestMain` with `lipgloss.SetColorProfile(termenv.TrueColor)` so the
   output is the same on every machine.
3. Implement `internal/tui/markdown/markdown.go`:
   - Parse with GFM and hard line breaks, so single newlines stay line breaks
     as on GitHub.
   - Walk the block nodes. Each block becomes `[]string`, with one blank row
     between blocks.
     - Heading: `Heading` style. An h1/h2 also gets a `Rule` line beneath it.
     - Paragraph: build the styled inline string first, then
       `ansi.Wrap(s, w, "")`.
     - Lists: a hanging indent (`• `, `1. `, `☐ `, `☑ `). A nested list
       indents 2 more cells.
     - Fenced or indented code: `CodeBlock` style, a 2-cell gutter, each row
       padded to the width. Rows are clipped with `ansi.Truncate`, never
       wrapped.
     - Blockquote: render the children at `w-2`, then put `│ ` before each
       row.
     - Table: column widths are the widest cell, header in bold, `─` under the
       header. If the table is wider than `w`, show each row as
       `header: value` lines instead.
     - Thematic break: a `Rule` line `w` wide.
     - HTML block or inline HTML: dropped.
     - Any other node: its text, through the paragraph path.
   - Inline spans: emphasis is bold or italic on `Body`, strikethrough is
     `Faint`, code spans are `Code`. A link is
     `ansi.SetHyperlink(url) + Link.Render(text) + ansi.ResetHyperlink()`,
     followed by ` (url)` in `Faint` when the text isn't the URL. Autolinks
     work the same way.
   - Trim trailing blank rows. Empty input returns nil.
4. Build `markdown.Styles` from `styles` in `internal/tui/view.go`
   (`newStyles`). Derive every style from `body` so the background carries
   through.
5. Cache the results: a small map keyed by `(src, w)` on the `App`, cleared
   when the theme changes. `View()` runs every frame.
6. Switch the call sites to `renderMarkdown(a, text, w)`, a thin wrapper
   around the cache:
   - `workbench.go:1053`: PR description
   - `threads.go:315` and `:322`: comment bodies, after `splitKind`
   - `ai.go:704`: AI overview. `ai.go:736` and `aiview.go:37`: findings.
     `ai.go:601`: ask answers.
   - Leave as they are: questions the user typed (`ai.go:597`, `:615`),
     errors, and attention lines.
7. Regenerate the app goldens that change (`go test ./internal/tui/...
   -tags=integration -update`) and review the diffs by eye.
8. Update `docs/usage.md` where it describes those screens, and add
   `internal/tui/markdown` to the package table in `AGENTS.md` (owned by
   `internal/tui`, imports nothing trail-specific).
9. Run `scripts/check`.

## Risks

- **Background holes:** a span style built from `lipgloss.NewStyle()`
  rather than `Body` resets the background in the middle of a row. Each
  element's golden test catches this.
- **Width math with OSC 8:** `ansi.Wrap` and `ansi.StringWidth` skip OSC
  sequences, but test a long link at width 30 anyway.
- **Indents in comment threads:** comment bodies are drawn inside an indent.
  Pass the inner width, never `w`.

## Out of scope

Syntax highlighting inside code blocks, images, footnotes, and changing the
AI prompt.

## Branch and PR

Branch `feat/tui-markdown`, PR title `feat(tui): render markdown in
descriptions, comments and ai text`.
