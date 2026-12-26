package tui

import (
	"context"
	"slices"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/mermaid"
)

// diagrams draws mermaid blocks as images and keeps the drawn ones. A view
// asks for a diagram while it lays its text out and can't wait for it, so
// it leaves the diagram in wanted, wakes the app, and shows a line in its
// place until the picture is there.
type diagrams struct {
	draw func(mermaid.Diagram) (mermaid.Picture, error)
	// out shows images; nil when nothing does.
	out pictureOutput
	// light says the page around the diagrams is light.
	light bool
	// quiet says the terminal shows images, or the reviewer turned them off,
	// so there is nothing to tell.
	quiet    bool
	pictures map[diagramKey]*picture
	// sources is what each picture sent was drawn from.
	sources map[uint32]string
	wanted  []diagramKey
	wake    chan struct{}
	// drawn counts the diagrams that have arrived, so rendered files are
	// laid out again with them.
	drawn int
	// missed says a view had an image to draw and no way to, and warned that
	// the reviewer was told.
	missed, warned bool
}

type diagramKey struct {
	src   string
	cols  int
	theme Theme
	light bool
}

type (
	diagramsWantedMsg struct{}
	diagramMsg        struct {
		key diagramKey
		pic mermaid.Picture
		err error
	}
)

func newDiagrams(ctx context.Context, opts Options) *diagrams {
	images := opts.Config.Review.Images
	d := &diagrams{
		quiet:    images != nil && !*images,
		pictures: map[diagramKey]*picture{},
		sources:  map[uint32]string{},
		wake:     make(chan struct{}, 1),
	}
	switch {
	case opts.Graphics != nil:
		d.out = opts.Graphics
	case opts.Page && opts.Diagrams != nil && !d.quiet:
		d.out = &pagePictures{live: map[uint32]PagePicture{}}
	}
	d.quiet = d.quiet || d.out != nil
	if d.out != nil && opts.Diagrams != nil {
		d.draw = func(m mermaid.Diagram) (mermaid.Picture, error) { return opts.Diagrams.Draw(ctx, m) }
	}
	return d
}

// diagramStep is what a diagram's width is rounded down to, in columns, so
// dragging a window's edge doesn't draw it again at every one.
const diagramStep = 8

// rows are a mermaid block as an image at most w cells wide, on base's
// background, or none and why.
func (d *diagrams) rows(s styles, base lipgloss.Style, src string, w int) ([]string, string) {
	if d.draw == nil {
		d.miss()
		return nil, ""
	}
	key := diagramKey{src: src, cols: max(w/diagramStep*diagramStep, diagramStep), theme: s.theme, light: d.light}
	p, ok := d.pictures[key]
	switch {
	case !ok:
		d.pictures[key] = &picture{}
		d.wanted = append(d.wanted, key)
		d.signal()
		fallthrough
	case p.id == 0 && p.why == "":
		return []string{base.Foreground(s.p.Muted).Render(ansi.Truncate("▣ diagram · drawing", w, "…"))}, ""
	case p.why != "":
		return nil, p.why
	}
	cells := bake(base)
	rows := placeholders(p.id, p.cols, p.rows)
	for i, row := range rows {
		// A picture is see-through, and shows its cells' background.
		rows[i] = cells.render(row)
	}
	return rows, ""
}

// miss notes an image that a terminal without images can't show.
func (d *diagrams) miss() {
	if d.quiet || d.missed {
		return
	}
	d.missed = true
	d.signal()
}

func (d *diagrams) signal() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// forget drops every picture, for a review that shows others.
func (d *diagrams) forget() {
	if d.out != nil && len(d.sources) > 0 {
		ids := make([]uint32, 0, len(d.sources))
		for id := range d.sources {
			ids = append(ids, id)
		}
		d.out.free(ids)
	}
	clear(d.pictures)
	clear(d.sources)
	d.wanted = nil
}

func (a *App) awaitDiagrams() tea.Cmd {
	return func() tea.Msg {
		select {
		case <-a.diagrams.wake:
			return diagramsWantedMsg{}
		case <-a.client.done:
			return stoppedMsg{}
		}
	}
}

// drawDiagrams starts drawing what the last view wanted, and says once that
// the terminal can't show it.
func (a *App) drawDiagrams() tea.Cmd {
	d := a.diagrams
	if d.missed && !d.warned {
		d.warned = true
		a.warn("this terminal doesn't show images: diagrams are drawn as text")
	}
	p := diagramPalette(a.opts.Theme, d.light)
	cmds := make([]tea.Cmd, 0, len(d.wanted))
	for _, key := range d.wanted {
		// Quitting doesn't wait for a drawing, as it does for the work of
		// a.do: a picture can't be stopped halfway.
		cmds = append(cmds, func() tea.Msg {
			pic, err := d.draw(mermaid.Diagram{Source: key.src, Width: key.cols * cellWidth, Palette: p})
			return diagramMsg{key: key, pic: pic, err: err}
		})
	}
	d.wanted = nil
	return tea.Batch(cmds...)
}

func (a *App) gotDiagram(msg diagramMsg) {
	d := a.diagrams
	p, ok := d.pictures[msg.key]
	if !ok || p.id != 0 {
		return
	}
	if msg.err != nil {
		p.why = errorText(msg.err)
	} else {
		p.cols, p.rows = fit(msg.pic.Width, msg.pic.Height, msg.key.cols, maxDiagramRows, d.out.aspect())
		p.id = d.out.send(msg.pic.PNG, p.cols, p.rows)
		d.sources[p.id] = msg.key.src
	}
	d.drawn++
	clear(a.styles.mdCache)
}

// Pi Roam's own page and panel, so a diagram has no edge there.
const (
	pageDark       = lipgloss.Color("#1B1B1B")
	pageDarkPanel  = lipgloss.Color("#2A2A2A")
	pageLight      = lipgloss.Color("#FCFCFC")
	pageLightPanel = lipgloss.Color("#EDEDED")
)

// diagramPalette draws diagrams in the theme's colours. A theme that uses the
// terminal's own has only names to give for those, so its diagrams are drawn
// in night's, or solarized-light's on a light page, on their own background.
func diagramPalette(t Theme, light bool) mermaid.Palette {
	p, canvas := t.palette, lipgloss.Color("")
	used := []lipgloss.Color{p.Bg, p.Text, p.Panel, p.AccentSoft, p.Info, p.Warn, p.Ok, p.Danger, p.AIAccent, p.Accent, p.ChgText, p.Muted}
	if slices.ContainsFunc(used, func(c lipgloss.Color) bool { return !hexColor.MatchString(string(c)) }) {
		name := "night"
		if light {
			name = "solarized-light"
		}
		if own, err := ThemeNamed(name, nil); err == nil {
			p = own.palette
		}
		if t.name == pageThemeName {
			p.Bg, p.Panel = pageDark, pageDarkPanel
			if light {
				p.Bg, p.Panel = pageLight, pageLightPanel
			}
		}
		canvas = p.Bg
	}
	series := []lipgloss.Color{p.Info, p.Warn, p.Ok, p.Danger, p.AIAccent, p.Accent, p.ChgText, p.Muted}
	out := mermaid.Palette{
		Canvas: string(canvas), Background: string(p.Bg), Text: string(p.Text), Muted: string(p.Muted), Line: string(p.Muted),
		Surface: string(p.Panel), SurfaceAlt: string(p.AccentSoft), Border: string(p.Accent), Accent: string(p.Accent), Critical: string(p.Danger),
	}
	for _, c := range series {
		out.Series = append(out.Series, string(c))
	}
	return out
}
