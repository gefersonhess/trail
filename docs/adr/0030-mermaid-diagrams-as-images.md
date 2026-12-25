# Mermaid diagrams as images

- Feature Name: `mermaid_diagrams_as_images`
- Start Date: 2026-12-24
- RFC PR: [gefersonhess/trail#205](https://github.com/gefersonhess/trail/pull/205)
- Tracking Issue: none

## Summary
[summary]: #summary

In a terminal that draws images, every `mermaid` block is drawn as one,
wherever trail renders Markdown: discussions, pull request descriptions,
threads, comments, AI answers and Markdown files. Pele and resvg do the
drawing inside trail, so there is nothing to install. Other terminals keep
the box-drawing text of [ADR 0025](0025-markdown-in-a-review.md), whose
Mermaid decision this one replaces, and the app says once that the terminal
doesn't show images.

## Motivation
[motivation]: #motivation

mermaid-ascii draws flowcharts, sequence diagrams and entity relationships. A
state diagram in a discussion showed as its source under `mermaid not drawn:
unsupported graph type 'stateDiagram'`, and so does every other type. Wide
flowcharts it does draw are cut at the pane's edge.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

`internal/mermaid` turns a diagram into a PNG:

```go
r := mermaid.New(cacheDir)
pic, err := r.Draw(ctx, mermaid.Diagram{Source: src, Width: 904, Palette: p})
```

The app draws off the screen's goroutine and shows `▣ diagram · drawing`
until the picture arrives. What a block shows:

| | the terminal draws images | it doesn't, or `images = false` |
| --- | --- | --- |
| Pele draws it | the picture | text, if mermaid-ascii can |
| Pele refuses it | text, if mermaid-ascii can | text, if mermaid-ascii can |
| neither can | its code, and Pele's reason | its code, and the reason |

The first diagram or image of a session in a terminal without images also
puts a warning in the corner ([ADR 0029](0029-messages-in-the-corner.md)).
With `images = false` there is no warning: the reviewer chose text.

Copying lines that include a picture copies its Mermaid source. In a review, a
changed diagram shows its old picture over its new one, and a comment on
either lands on the first line of its source that changed.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **Layout.** [Pele](https://www.npmjs.com/package/pele) (MIT) lays Mermaid
  out as SVG without a browser. Its single JavaScript file runs in goja, a
  JavaScript engine written in Go. It is asked to fit the pane's width, so a
  wide flowchart turns vertical instead of shrinking.
- **Colour.** Pele leaves its colours as CSS variables, which resvg doesn't
  read, so trail writes them out from the theme, charts' series included. The
  `terminal` theme has no colours of its own to give: its diagrams are drawn
  in `night`'s, on their own background.
- **Pixels.** resvg's WebAssembly build for JavaScript (MPL-2.0) runs in
  wazero, which the SQLite driver already brings in. trail provides the 18
  functions wasm-bindgen expects of its host. Text is drawn in Liberation Sans
  (OFL), which is embedded.
- **Cost.** The binary grows by about 14 MB. Compiling resvg takes about two
  seconds the first time and is kept in the user's cache directory. After
  that the engines load in about 0.2 s, at the first diagram, and a diagram
  takes under 0.1 s on average.
- **Untrusted source.** Anyone who can comment can write a diagram. The
  engines have no network, files or processes to reach. Links and images in a
  diagram are off. Pele refuses a source over 50,000 characters, layout stops
  after 5 s, the JavaScript stack is bounded, and a picture has at most 4
  million pixels. Each picture gets a fresh resvg instance.
- **Size on screen.** A picture is as wide as its pane, not as a paragraph,
  and at most 36 rows, so a whole diagram fits a window.
- **Licences.** The release archives carry the embedded files' licences.

## Drawbacks
[drawbacks]: #drawbacks

- The binary goes from 18 to 32 MB.
- trail needs Go 1.25 to build, up from 1.24: goja uses `golang.org/x/text`,
  whose first version without GO-2026-5970, an endless loop on bad input,
  needs it.
- A terminal or multiplexer that says it draws images but drops them shows
  empty cells, and no warning. `images = false` is the way out.
- Rasterising can't be stopped halfway: making wazero check for it takes five
  times as long. A diagram made to be slow, such as 250 nested subgraphs,
  holds up the diagrams after it for some seconds; the screen doesn't wait.
- Liberation Sans has no Chinese, Japanese, Korean or Arabic. A diagram with
  letters it lacks falls back to text rather than show empty labels. Emoji
  are left blank.
- A new resvg build renames the functions it expects of its host, so updating
  it means updating `internal/mermaid/glue.go`.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **mermaid-cli** draws exactly what GitHub does, but needs Node and a
  headless browser installed.
- **Mermaid itself in goja** needs a browser's DOM to measure text.
- **Kroki or mermaid.ink** would send private discussions to another server.
- **resvg-go** wraps resvg for wazero already. It is GPL-3 and carries a build
  from 2023.
- **oksvg, a rasteriser in Go**, has no text support.
- **More types in mermaid-ascii** would each need a parser and a layout.

## Prior art
[prior-art]: #prior-art

Obsidian's team wrote Pele to draw Mermaid quickly without a browser.
plannotator draws diagrams with Mermaid, since its review runs in a browser.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

None.

## Future possibilities
[future-possibilities]: #future-possibilities

- A key that opens a diagram over the whole window.
- SVG images in Markdown files, which resvg can draw too.
- A font with more scripts.
