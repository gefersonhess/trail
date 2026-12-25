// Package terminal runs a program in a terminal of its own and draws that
// terminal as rows, so a screen can show the reviewer's editor in a box.
package terminal

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"

	"github.com/gefersonhess/trail/internal/guard"
)

// hangUpGrace is how long a program gets to save its recovery files once
// it's told its terminal is gone, before it is killed.
const hangUpGrace = 2 * time.Second

var errNoProgram = errors.New("no program to run")

// Options are the terminal's size in cells, and the colors a program that asks
// for them is told, such as an editor choosing between dark and light. Nil
// colors are white on black.
type Options struct {
	Width, Height          int
	Foreground, Background color.Color
}

// Terminal is a program running in a terminal. All but Next is for one
// goroutine, the one that draws.
type Terminal struct {
	screen *cvt.SafeEmulator
	pty    *os.File
	// closing keeps a resize from reaching pty while it is being closed.
	closing sync.Mutex
	// changed holds one signal, so output arriving while nobody waits in Next
	// is neither lost nor holds the program up.
	changed chan struct{}
	done    chan struct{}
	// err is why the program ended, once done is closed.
	err error
}

// Start runs args in a terminal until it exits or ctx is done. Every
// goroutine it starts is counted by wg.
func Start(ctx context.Context, wg *sync.WaitGroup, args []string, opts Options) (*Terminal, error) {
	if len(args) == 0 {
		return nil, errNoProgram
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, args[0], args[1:]...) //nolint:gosec // G204: running the caller's program is what this is for.
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGHUP) }
	cmd.WaitDelay = hangUpGrace
	blocking, err := pty.StartWithSize(cmd, size(opts.Width, opts.Height))
	if err != nil {
		cancel()
		return nil, fmt.Errorf("starting the program: %w", err)
	}
	f, err := nonblocking(blocking)
	if err != nil {
		cancel()
		return nil, errors.Join(err, cmd.Wait())
	}
	screen := cvt.NewSafeEmulator(max(opts.Width, 1), max(opts.Height, 1))
	screen.SetDefaultForegroundColor(opts.Foreground)
	screen.SetDefaultBackgroundColor(opts.Background)
	t := &Terminal{screen: screen, pty: f, changed: make(chan struct{}, 1), done: make(chan struct{})}
	in := newInput()
	guard.Go(ctx, wg, func() { t.show() })
	guard.Go(ctx, wg, func() { in.collect(screen) })
	guard.Go(ctx, wg, func() { in.send(f) })
	guard.Go(ctx, wg, func() {
		defer cancel()
		err := cmd.Wait()
		in.close()
		t.closing.Lock()
		defer t.closing.Unlock()
		t.err = errors.Join(err, f.Close(), screen.Close())
		close(t.done)
	})
	return t, nil
}

// nonblocking is f, which it closes, as a file whose Close interrupts reads
// and writes. Closing the blocking one the pty package opens waits for them,
// forever when the program stopped reading.
func nonblocking(f *os.File) (*os.File, error) {
	conn, err := f.SyscallConn()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("reaching the terminal: %w", err), f.Close())
	}
	fd := -1
	var dupErr error
	err = conn.Control(func(from uintptr) {
		syscall.ForkLock.RLock()
		defer syscall.ForkLock.RUnlock()
		if fd, dupErr = syscall.Dup(int(from)); dupErr == nil {
			syscall.CloseOnExec(fd)
		}
	})
	if err := errors.Join(err, dupErr, f.Close()); err != nil {
		return nil, fmt.Errorf("copying the terminal's descriptor: %w", err)
	}
	if err := syscall.SetNonblock(fd, true); err != nil {
		return nil, fmt.Errorf("unblocking the terminal: %w", errors.Join(err, syscall.Close(fd)))
	}
	return os.NewFile(uintptr(fd), f.Name()), nil
}

// show feeds what the program prints to the screen until the program ends.
func (t *Terminal) show() {
	buf := make([]byte, 32*1024)
	for {
		n, err := t.pty.Read(buf)
		if n > 0 {
			if _, err := t.screen.Write(buf[:n]); err != nil {
				return
			}
			select {
			case t.changed <- struct{}{}:
			default:
			}
		}
		if err != nil {
			return
		}
	}
}

// Next waits until there is something new to draw, or the program ended and
// why.
func (t *Terminal) Next(ctx context.Context) (ended bool, err error) {
	select {
	case <-t.done:
		return true, t.err
	case <-t.changed:
		return false, nil
	case <-ctx.Done():
		return false, fmt.Errorf("waiting for the program: %w", ctx.Err())
	}
}

// Resize does nothing once the program has ended.
func (t *Terminal) Resize(width, height int) error {
	t.closing.Lock()
	defer t.closing.Unlock()
	select {
	case <-t.done:
		return nil
	default:
	}
	t.screen.Resize(max(width, 1), max(height, 1))
	if err := pty.Setsize(t.pty, size(width, height)); err != nil {
		return fmt.Errorf("resizing the program's terminal: %w", err)
	}
	return nil
}

func size(width, height int) *pty.Winsize {
	cells := func(n int) uint16 { return uint16(min(max(n, 1), math.MaxUint16)) }
	return &pty.Winsize{Cols: cells(width), Rows: cells(height)}
}

// Rows are the screen's rows, each as wide as the terminal, with the cursor
// drawn in. base is the escape sequence for the colors of cells the program
// left alone.
func (t *Terminal) Rows(base string) []string {
	screen := uv.NewScreenBuffer(t.screen.Width(), t.screen.Height())
	t.screen.Draw(screen, screen.Bounds())
	if at := t.screen.CursorPosition(); !t.screen.CursorHidden() {
		if c := screen.CellAt(at.X, at.Y); c != nil {
			c = c.Clone()
			if style, _ := t.screen.CursorStyle(); style == cvt.CursorBlock {
				c.Style.Attrs ^= uv.AttrReverse
			} else {
				c.Style.Underline = uv.UnderlineSingle
			}
			screen.SetCell(at.X, at.Y, c)
		}
	}
	rows := make([]string, screen.Height())
	for y := range rows {
		rows[y] = row(screen, y, base)
	}
	return rows
}

func row(screen uv.ScreenBuffer, y int, base string) string {
	var b strings.Builder
	b.WriteString(ansi.ResetStyle + base)
	var last uv.Style
	for x := 0; x < screen.Width(); {
		c := screen.CellAt(x, y)
		if c == nil || c.Width < 1 {
			c = &uv.EmptyCell
		}
		if !c.Style.Equal(&last) {
			b.WriteString(ansi.ResetStyle + base)
			if !c.Style.IsZero() {
				b.WriteString(c.Style.String())
			}
			last = c.Style
		}
		b.WriteString(c.Content)
		x += c.Width
	}
	b.WriteString(ansi.ResetStyle)
	return b.String()
}

// input is what was typed and the program hasn't read yet. It holds any
// amount, so a program that stopped reading never blocks who is typing.
type input struct {
	mu      sync.Mutex
	arrived *sync.Cond
	waiting []byte
	closed  bool
}

func newInput() *input {
	in := &input{}
	in.arrived = sync.NewCond(&in.mu)
	return in
}

// collect takes what the terminal sends the program until the terminal
// closes.
func (in *input) collect(from io.Reader) {
	buf := make([]byte, 4*1024)
	for {
		n, err := from.Read(buf)
		in.mu.Lock()
		in.waiting = append(in.waiting, buf[:n]...)
		in.mu.Unlock()
		in.arrived.Signal()
		if err != nil {
			return
		}
	}
}

func (in *input) send(to io.Writer) {
	for {
		in.mu.Lock()
		for len(in.waiting) == 0 && !in.closed {
			in.arrived.Wait()
		}
		next, closed := in.waiting, in.closed
		in.waiting = nil
		in.mu.Unlock()
		if closed {
			return
		}
		if _, err := to.Write(next); err != nil {
			return
		}
	}
}

func (in *input) close() {
	in.mu.Lock()
	in.closed = true
	in.mu.Unlock()
	in.arrived.Signal()
}
