# Markdown files in a review

- Feature Name: `markdown_in_a_review`
- Start Date: 2026-12-18
- RFC PR: [gefersonhess/trail#179](https://github.com/gefersonhess/trail/pull/179)
- Tracking Issue: none

## Summary
[summary]: #summary

> [ADR 0030](0030-mermaid-diagrams-as-images.md) replaces how `mermaid` blocks
> are drawn in a terminal that draws images.

A changed Markdown file opens rendered, not as a line diff: changed blocks
show their old version over their new one, `mermaid` blocks are drawn as
box-drawing text, and the file's own images are drawn with the kitty
graphics protocol. Every rendered row stays a line of the file, so comments,
hunks and seen marks work unchanged. A review with no paths lists its files
as a tree in the rail.

## Motivation
[motivation]: #motivation

Docs, plans and READMEs change in pull requests too, and a line diff of
Markdown is hard to read: markup hides the text, a reflowed paragraph shows
as a wall of `-` and `+`, and a diagram is its source. plannotator renders
Markdown for its document review but shows a changed `.md` file in its code
review as a line diff; its browser review renders it with Mermaid and images
drawn. Reviewing a docs-only change in trail also showed an empty `paths`
section, since paths need a language server and Markdown has none.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Open a `.md`, `.markdown` or `.mdx` file in a review and it is rendered by
`internal/tui/markdown`, the same renderer as a pull request's description.
A block that changed shows its old version in faded red under `-`, then its
new version under `+`; a removed block shows where it was. `p` switches to
the source diff for the rest of the review, and `review.render_markdown`
picks which opens first.

Each rendered row is a diff line on a source line: a code block's rows are
its own lines, and any other block's rows are its first changed line (or its
first line when it didn't change). A comment on a rendered paragraph lands on
a line GitHub shows. A row also carries the hunks its block touches, so `]h`,
`mh` and seen marks find them.

A ` ```mermaid ` block is drawn by mermaid-ascii as boxes and arrows, in the
terminal's own cells. An image the file shows is read through `review/image`
at the side its block came from and drawn over placeholder cells, in a
terminal that answers the kitty graphics query when trail starts.

With no paths, the files-on-no-path group opens as `files`, a tree of folders
and files with each file's seen mark and line counts.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **Blocks.** `markdown.Blocks` lays a file out as top-level blocks, each item
  of a top-level list a block of its own, with the source lines each spans
  (from goldmark's text segments). The app lays both versions out and walks
  the diff's lines in order: an unchanged line emits its new block once; a
  deleted line emits its old block when it has no new counterpart, and an old
  block that shares an unchanged line with a new block is emitted right
  before it.
- **Drawing.** A rendered row is drawn three ways (normal, cursor,
  selection) so the cursor's background reaches across styled text. The
  layout is redone when the diff box's width changes or an image arrives.
- **Mermaid.** mermaid-ascii's `pkg/render` is compiled in; nothing runs at
  review time. It panics on some input, so the call recovers and the block
  shows its code with the reason.
- **Images.** `review/image` answers PNG, JPEG or GIF of at most 8 MiB and
  4096×4096 pixels, checked from the header before a client decodes it. The
  app converts to PNG, sizes the image to at most 80 columns and 20 rows
  assuming cells twice as tall as wide, and queues the protocol's transmit
  and virtual placement in `tui.Graphics`. Bubble Tea drops the protocol's
  escape sequences from a view, so `Graphics` is the program's output and
  writes what is queued before each frame. The view draws U+10EEEE cells
  coloured with the image id and numbered by the protocol's diacritics.
  `Graphics.Clear` frees the images when the app quits.
- **Addresses.** An image's address is read as GitHub reads it: from the
  file's folder, or from the root with a leading `/`. One that leaves the
  repository is not read, and one on another server is never fetched.

## Drawbacks
[drawbacks]: #drawbacks

- A comment on a long paragraph lands on its first changed line, not the line
  of the word the reviewer was reading. `p` gives line precision.
- A one-word edit shows the whole paragraph twice; there are no word marks
  inside rendered text yet.
- Images need the kitty protocol. A terminal or multiplexer that answers the
  query but doesn't pass placeholders on shows empty cells.
- The cell aspect ratio is assumed, so an image can look a little stretched.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **plannotator's three views (Source, Changes, Read).** Read is the rendered
  view with unchanged runs unfolded, which `o` already does, so two views and
  one key cover it.
- **A separate rendered pane with no diff lines under it.** Comments, hunks
  and seen marks would each need a second path; keeping rows as diff lines
  reuses all of them.
- **Mermaid as an image** (render SVG, rasterise, draw with the protocol)
  covers more diagram types but needs graphics; box-drawing text works in
  every terminal. Images can be added later for the types text can't draw.
- **Fetching remote images on request.** A tracking pixel in a pull request
  would learn who reviewed it and when; trail never fetches them.
- **Sixel or iTerm2 images.** They draw at the cursor, which Bubble Tea's
  renderer moves and redraws over; placeholders are ordinary cells it keeps.

## Prior art
[prior-art]: #prior-art

plannotator-tui renders Markdown per block with a source map from rendered
characters back to source bytes; trail needs only lines, which goldmark keeps.
plannotator's browser review stacks a changed section's old version over its
new one, holds remote images until asked, and reads images at the side of the
diff they belong to; trail does the same, without the "load anyway" button.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Whether word-level marks inside rendered paragraphs are worth their cost.

## Future possibilities
[future-possibilities]: #future-possibilities

- Word marks from difftastic's token ranges, mapped through the line map.
- Mermaid diagram types box-drawing can't show, drawn as images.
- SVG images, and binary files such as a changed screenshot in the file tree.
