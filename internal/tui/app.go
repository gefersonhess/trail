// Package tui is trail's terminal app. It is a protocol v1 client: everything
// it knows about a review comes from the server over the connection it is
// given.
package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/protocol"
)

// Until the terminal reports its size, the app lays itself out for the size
// the screens were designed at.
const (
	designWidth  = 120
	designHeight = 40
)

// Review names what to review: two revisions of a repository.
type Review struct {
	Repo string
	Base string
	Head string
}

type Options struct {
	Theme Theme
	// Version is the app's own version, sent to the server.
	Version string
	// Review opens on the review screen; nil opens on the inbox.
	Review *Review
}

type screen int

const (
	screenUnset screen = iota
	screenInbox
	screenReview
	screenSettings
)

var screens = []screen{screenInbox, screenReview, screenSettings}

// App is the Bubble Tea model of the whole app.
type App struct {
	client  *client
	request func(method string, params, out any) error
	logErr  func(msg string, err error)
	styles  styles
	opts    Options

	screen        screen
	width, height int
	help          bool
	notice        string

	review reviewState
}

type reviewState struct {
	opened   *protocol.OpenResult
	progress *protocol.Progress
	paths    *protocol.Paths
	failed   *protocol.Failed
	err      error
	// early holds notifications that came before the review/open answer
	// named the review; they are applied once it does.
	early []notification
}

var _ tea.Model = (*App)(nil)

// New connects to a server that reads r's requests from w and answers on r.
// Close ends the session.
func New(ctx context.Context, r io.Reader, w io.WriteCloser, opts Options) *App {
	c := newClient(ctx, r, w)
	start := screenInbox
	if opts.Review != nil {
		start = screenReview
	}
	return &App{
		client: c,
		request: func(method string, params, out any) error {
			return c.call(ctx, method, params, out)
		},
		logErr: func(msg string, err error) {
			logging.From(ctx).Error(msg, "error", err)
		},
		styles: newStyles(opts.Theme),
		opts:   opts,
		screen: start,
		width:  designWidth,
		height: designHeight,
	}
}

// Close ends the session with the server and waits for the connection to
// wind down.
func (a *App) Close() error {
	return a.client.close()
}

type (
	openedMsg  struct{ result protocol.OpenResult }
	readyMsg   struct{}
	failedMsg  struct{ err error }
	noteMsg    notification
	stoppedMsg struct{}
)

func (a *App) Init() tea.Cmd {
	return tea.Batch(a.safe(a.start), a.listen())
}

// safe runs a command's work through guard, so a panic fails that action and
// leaves the app running.
func (a *App) safe(work func() tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, err := guard.Call(func() (tea.Msg, error) { return work(), nil })
		if err != nil {
			a.logErr("app.crashed", err)
			return failedMsg{err: err}
		}
		return msg
	}
}

func (a *App) start() tea.Msg {
	err := a.request(protocol.MethodInitialize, protocol.InitializeParams{
		ProtocolVersion: protocol.Current,
		Client:          protocol.Peer{Name: "trail", Version: a.opts.Version},
	}, nil)
	if err != nil {
		return failedMsg{err: fmt.Errorf("starting the server session: %w", err)}
	}
	if a.opts.Review == nil {
		return readyMsg{}
	}
	var result protocol.OpenResult
	err = a.request(protocol.MethodReviewOpen, protocol.OpenParams{
		RepoPath: a.opts.Review.Repo,
		Base:     a.opts.Review.Base,
		Head:     a.opts.Review.Head,
	}, &result)
	if err != nil {
		return failedMsg{err: fmt.Errorf("opening the review: %w", err)}
	}
	return openedMsg{result: result}
}

// listen waits for the server's next notification.
func (a *App) listen() tea.Cmd {
	return func() tea.Msg {
		select {
		case n := <-a.client.notes:
			return noteMsg(n)
		case <-a.client.done:
			return stoppedMsg{}
		}
	}
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
	case tea.KeyMsg:
		return a, a.key(msg.String())
	case readyMsg:
	case openedMsg:
		a.review.opened = &msg.result
		for _, n := range a.review.early {
			a.note(n)
		}
		a.review.early = nil
	case failedMsg:
		a.review.err = msg.err
		a.notice = errorText(msg.err)
	case noteMsg:
		a.note(notification(msg))
		return a, a.listen()
	case stoppedMsg:
	}
	return a, nil
}

func (a *App) key(k string) tea.Cmd {
	switch k {
	case "ctrl+c":
		return tea.Quit
	case "q":
		if a.help {
			a.help = false
			return nil
		}
		return tea.Quit
	case "esc":
		a.help = false
	case "?":
		a.help = !a.help
	case "tab":
		a.screen = a.step(1)
	case "shift+tab":
		a.screen = a.step(-1)
	case "1":
		a.screen = screenInbox
	case "2":
		a.screen = screenReview
	case "3":
		a.screen = screenSettings
	}
	return nil
}

func (a *App) step(by int) screen {
	for i, s := range screens {
		if s == a.screen {
			return screens[(i+by+len(screens))%len(screens)]
		}
	}
	return screenInbox
}

func (a *App) note(n notification) {
	if a.review.opened == nil {
		a.review.early = append(a.review.early, n)
		return
	}
	id := a.review.opened.Review
	switch n.method {
	case protocol.NotifyProgress:
		var p protocol.Progress
		if a.decode(n, &p) && p.Review == id {
			a.review.progress = &p
		}
	case protocol.NotifyPaths:
		var p protocol.Paths
		if a.decode(n, &p) && p.Review == id {
			a.review.paths = &p
		}
	case protocol.NotifyFailed:
		var f protocol.Failed
		if a.decode(n, &f) && f.Review == id {
			a.review.failed = &f
		}
	}
}

func (a *App) decode(n notification, out any) bool {
	if err := json.Unmarshal(n.params, out); err != nil {
		a.logErr("app.notification", fmt.Errorf("decoding %s: %w", n.method, err))
		return false
	}
	return true
}

// errorText is what the reviewer reads for err: the server's own message for
// an error answer, the whole chain otherwise.
func errorText(err error) string {
	var answer protocol.ErrorObject
	if errors.As(err, &answer) {
		return answer.Message
	}
	return err.Error()
}
