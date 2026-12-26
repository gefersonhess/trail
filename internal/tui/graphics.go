package tui

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/muesli/cancelreader"
)

// Graphics is the program's output in a terminal that draws images with
// the kitty graphics protocol. Bubble Tea drops the protocol's escape
// sequences from a view, so an image goes out here, before the next frame,
// and the view draws it with Unicode placeholders: ordinary cells whose
// colour names the image.
type Graphics struct {
	f       *os.File
	mu      sync.Mutex
	pending []byte
	next    uint32
}

// NewGraphics wraps the terminal the program draws on.
func NewGraphics(f *os.File) *Graphics {
	return &Graphics{f: f, next: firstImageID}
}

// firstImageID starts trail's image ids away from the small ones other
// programs in the same terminal tend to use.
const firstImageID = 0x7a0000

func (g *Graphics) Read(p []byte) (int, error) {
	n, err := g.f.Read(p)
	if err != nil {
		return n, fmt.Errorf("reading the terminal: %w", err)
	}
	return n, nil
}

// aspect is the ratio of a cell's height to its width, which the terminal
// doesn't say.
func (g *Graphics) aspect() float64 { return 2 }

func (g *Graphics) Fd() uintptr { return g.f.Fd() }

// Close leaves the terminal open: the program doesn't own it.
func (g *Graphics) Close() error { return nil }

// Write sends any image waiting, then the frame.
func (g *Graphics) Write(p []byte) (int, error) {
	g.mu.Lock()
	pending := g.pending
	g.pending = nil
	g.mu.Unlock()
	if len(pending) > 0 {
		if _, err := g.f.Write(pending); err != nil {
			return 0, fmt.Errorf("sending an image: %w", err)
		}
	}
	n, err := g.f.Write(p)
	if err != nil {
		return n, fmt.Errorf("writing a frame: %w", err)
	}
	return n, nil
}

// free drops images from the terminal, before the next frame.
func (g *Graphics) free(ids []uint32) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, id := range ids {
		g.pending = fmt.Appendf(g.pending, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
	}
}

// Clear frees the images sent, which the terminal otherwise keeps after
// the app quits.
func (g *Graphics) Clear() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	var b bytes.Buffer
	for id := uint32(firstImageID); id < g.next; id++ {
		fmt.Fprintf(&b, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
	}
	g.pending = nil
	if b.Len() == 0 {
		return nil
	}
	if _, err := g.f.Write(b.Bytes()); err != nil {
		return fmt.Errorf("freeing images: %w", err)
	}
	return nil
}

// chunk is the most base64 one escape sequence carries, as the protocol
// asks.
const chunk = 4096

// send queues a PNG for the terminal, placed virtually over cols×rows
// cells, and returns the id its placeholders name.
func (g *Graphics) send(png []byte, cols, rows int) uint32 {
	g.mu.Lock()
	defer g.mu.Unlock()
	id := g.next
	g.next++
	data := base64.StdEncoding.EncodeToString(png)
	var b bytes.Buffer
	for i := 0; i < len(data) || i == 0; i += chunk {
		part := data[i:min(i+chunk, len(data))]
		more := 0
		if i+chunk < len(data) {
			more = 1
		}
		if i == 0 {
			fmt.Fprintf(&b, "\x1b_Ga=t,f=100,t=d,i=%d,q=2,m=%d;%s\x1b\\", id, more, part)
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", more, part)
		}
	}
	fmt.Fprintf(&b, "\x1b_Ga=p,U=1,i=%d,c=%d,r=%d,q=2\x1b\\", id, cols, rows)
	g.pending = append(g.pending, b.Bytes()...)
	return id
}

// placeholder is the U+10EEEE cell the protocol draws an image over.
const placeholder = "\U0010EEEE"

// diacritics number a placeholder's row and column, from the protocol's
// rowcolumn-diacritics.txt.
var diacritics = []rune{
	0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D, 0x033E, 0x033F,
	0x0346, 0x034A, 0x034B, 0x034C, 0x0350, 0x0351, 0x0352, 0x0357,
	0x035B, 0x0363, 0x0364, 0x0365, 0x0366, 0x0367, 0x0368, 0x0369,
	0x036A, 0x036B, 0x036C, 0x036D, 0x036E, 0x036F, 0x0483, 0x0484,
	0x0485, 0x0486, 0x0487, 0x0592,
}

const (
	// maxImageRows keeps an image to a share of the screen.
	maxImageRows = 20
	// maxDiagramRows lets a whole diagram, whose text has to be read, fill a
	// window. It is as many rows as diacritics numbers.
	maxDiagramRows = 36
)

// imageColor names an image to its cells.
const imageColor = "\x1b[38;2;%d;%d;%dm"

// placeholders are the rows of cells an image id is drawn over. A row names
// its first cell's row and column; the cells after it count on from there.
func placeholders(id uint32, cols, rows int) []string {
	rows = min(rows, len(diacritics))
	color := fmt.Sprintf(imageColor, id>>16&0xff, id>>8&0xff, id&0xff)
	out := make([]string, 0, rows)
	for r := range rows {
		out = append(out, color+placeholder+string(diacritics[r])+string(diacritics[0])+
			strings.Repeat(placeholder, max(cols-1, 0))+"\x1b[39m")
	}
	return out
}

// imageOn is the image a row of placeholders draws.
func imageOn(row string) (uint32, bool) {
	before, _, ok := strings.Cut(row, placeholder)
	at := strings.LastIndex(before, "\x1b[")
	if !ok || at < 0 {
		return 0, false
	}
	return imageNamed(before[at:])
}

// imageNamed is the image an imageColor sequence names.
func imageNamed(seq string) (uint32, bool) {
	var r, g, b uint32
	if _, err := fmt.Sscanf(seq, imageColor, &r, &g, &b); err != nil {
		return 0, false
	}
	return r<<16 | g<<8 | b, true
}

// graphicsQuery asks for a 1×1 image without keeping it, then the primary
// device attributes, which every terminal answers: a terminal that knows
// the protocol answers the image first.
const graphicsQuery = "\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\\x1b[c"

// SupportsGraphics asks the terminal whether it draws kitty graphics,
// waiting at most wait for the answer. Run it before the program reads its
// input.
func SupportsGraphics(in, out *os.File, wait time.Duration) (bool, error) {
	if !term.IsTerminal(in.Fd()) || !term.IsTerminal(out.Fd()) {
		return false, nil
	}
	state, err := term.MakeRaw(in.Fd())
	if err != nil {
		return false, fmt.Errorf("putting the terminal in raw mode: %w", err)
	}
	defer func() { _ = term.Restore(in.Fd(), state) }()
	cr, err := cancelreader.NewReader(in)
	if err != nil {
		return false, fmt.Errorf("reading the terminal: %w", err)
	}
	defer func() { _ = cr.Close() }()
	if _, err := io.WriteString(out, graphicsQuery); err != nil {
		return false, fmt.Errorf("asking the terminal: %w", err)
	}
	timer := time.AfterFunc(wait, func() { cr.Cancel() })
	defer timer.Stop()
	return readGraphicsAnswer(cr)
}

// readGraphicsAnswer reads until the device attributes answer, which ends
// the terminal's reply, and reports whether the image query was answered
// OK before it.
func readGraphicsAnswer(r io.Reader) (bool, error) {
	var got []byte
	buf := make([]byte, 256)
	for {
		n, err := r.Read(buf)
		got = append(got, buf[:n]...)
		if da := bytes.Index(got, []byte("\x1b[?")); da >= 0 && bytes.IndexByte(got[da:], 'c') >= 0 {
			return bytes.Contains(got[:da], []byte("_Gi=31;OK")), nil
		}
		if errors.Is(err, cancelreader.ErrCanceled) || errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("reading the terminal's answer: %w", err)
		}
	}
}
