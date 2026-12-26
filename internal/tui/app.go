// Package tui is trail's terminal app. It is a protocol v1 client: everything
// it knows about a review comes from the server over the connection it is
// given. Review state lives in the store and GitHub is reached through the
// forge client, both handed in by the command that builds the app.
package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"sync"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/mermaid"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui/terminal"
)

// Until the terminal reports its size, the app lays itself out for the size
// the screens were designed at.
const (
	designWidth  = 120
	designHeight = 40
)

// Review names what to review: two revisions of a repository, and the pull
// request they belong to, if any.
type Review struct {
	// Repo is the repository's folder; empty when the server finds Pull.
	Repo string
	Base string
	Head string
	// Fetch names a remote to fetch Base and Head from first.
	Fetch string
	Pull  *PullRef
	// RunBuild lets the review run the repository's own build (ADR 0034).
	RunBuild bool
	// Discussion opens a discussion instead of a code review; the other
	// fields are unused then.
	Discussion *DiscussionRef

	// scope and branch say which of Options.Folder's changes these are.
	scope  folderScope
	branch string
}

// PullRef is a pull request on a host.
type PullRef struct {
	Host   string
	Repo   string
	Number int
}

type Options struct {
	Theme Theme
	// ThemeFiles holds the reviewer's own themes as <name>.toml; nil for none.
	ThemeFiles fs.FS
	// Version is the app's own version, sent to the server.
	Version string
	// Review opens on the review screen; nil opens on the inbox.
	Review *Review
	// Folder is a work tree whose changes the app opens on when Review is nil,
	// and follows as its files change (ADR 0043).
	Folder string
	// Store keeps review state; nil keeps it for this run only.
	Store *store.Store
	// Forge reaches a host's GitHub; nil, or nil for a host, means none.
	Forge  func(host string) *forge.Client
	Config config.Config
	// ClonePath is where trail watch keeps a repository's bare clone.
	ClonePath func(host, repo string) string
	// ConfigPath is where the settings screen writes Config; empty keeps
	// changes for this run only.
	ConfigPath string
	// Agent runs the AI agent on a prompt and returns its answer; nil means
	// no agent (ADR 0020).
	Agent func(ctx context.Context, ai config.AI, prompt string) (string, error)
	// Graphics draws images; nil draws their alt text, and diagrams as text.
	Graphics *Graphics
	// Diagrams draws Mermaid diagrams for Graphics, or the page, to show.
	Diagrams *mermaid.Renderer
	// Clipboard copies text; nil uses the system's clipboard tool.
	Clipboard func(ctx context.Context, text string) error
	// OpenURL opens a page in a browser; nil uses the system's.
	OpenURL func(ctx context.Context, url string) error
	// Shared says the app runs on a machine the reviewer shares with others
	// (ADR 0041). The server then finds pull requests itself, nothing of the
	// reviewer's runs there, and signing in happens outside the app.
	Shared bool
	// Own says that the config and the store are the ones the reviewer's
	// terminal app uses, though the app is Shared.
	Own bool
	// Page has the app drawn by a web page, through App.Page.
	Page bool
	// Discuss sends to the agent of the Pi Roam session the app is shown in;
	// nil means it isn't shown in one.
	Discuss func(ctx context.Context, m SessionMessage) error
	// OpenChat shows the pull request's own chat, making it when there is none
	// yet, and sends m there when it has text. nil means there are no such
	// chats (ADR 0043).
	OpenChat func(ctx context.Context, m SessionMessage) error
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
	client *client
	// do runs work with the app's context: requests, store and GitHub.
	do     func(func(ctx context.Context) tea.Msg) tea.Cmd
	logErr func(msg string, err error)
	// startTerminal runs a program in a terminal until Close, which hangs it
	// up with hangUp.
	startTerminal func(args []string, opts terminal.Options) (*terminal.Terminal, error)
	hangUp        context.CancelFunc
	// discuss is Options.Discuss until Close, which doesn't wait for a
	// session that is slow to answer.
	discuss func(m SessionMessage) error
	// openChat is Options.OpenChat until Close, likewise.
	openChat func(m SessionMessage) error
	// editor is the reviewer's editor while it floats over the app or is hidden.
	editor *floatingEditor
	// editing is true from the key that opens an editor until it closes, so
	// pressing the key twice doesn't open two.
	editing bool
	// quitAsked is the key that asked to quit while an editor was hidden,
	// until another key.
	quitAsked string
	// othersMayRead is true once the reviewer sent code to a session that
	// isn't private, knowing it.
	othersMayRead bool
	styles        styles
	opts          Options
	// diagrams draws the mermaid blocks of everything rendered as Markdown.
	diagrams *diagrams

	screen        screen
	width, height int
	// help is the keys overlay while it is open.
	help *help
	// notice is the last thing said, until the next key, and errors are the
	// ones the corner shows until the reviewer hides them. log keeps the
	// errors and warnings, for the messages box.
	notice   message
	errors   []message
	log      []message
	messages *messages
	keys     keyseq

	review      *review
	folder      folder
	inbox       inbox
	inboxSearch *popup
	settings    settings
	sizes       sizer
	// focus is the focused box of each layout, by the layout's name.
	focus   map[string]int
	pointer pointer
	// drawing collects the boxes drawn for a page, and pageBoxes and pagePop
	// are the last page's, for its mouse. bodyRows is the diff's height there.
	drawing   *pageDrawing
	pageBoxes []PageBox
	pagePop   *PageBox
	bodyRows  int
	// gHeld is true right after a g that started no command, so a t or T
	// next switches screens.
	gHeld    bool
	entering bool
	// history is the screens left for another, the last one most recent,
	// for back to return to.
	history []screen

	mu     sync.Mutex
	closed bool
	wg     sync.WaitGroup
}

var _ tea.Model = (*App)(nil)

// New connects to a server that reads the app's requests from w and answers
// on r. Close ends the session.
func New(ctx context.Context, r io.Reader, w io.WriteCloser, opts Options) *App {
	c := newClient(ctx, r, w)
	if opts.Page {
		if opts.Config.Theme != "" && opts.Config.Theme != "terminal" {
			if theme, err := ThemeNamed(opts.Config.Theme, opts.ThemeFiles); err == nil {
				opts.Theme = theme
			} else {
				opts.Theme = pageTheme()
			}
		} else {
			opts.Theme = pageTheme()
		}
	}
	stylesTheme := opts.Theme
	if opts.Page {
		stylesTheme = pageTheme()
	}
	d := newDiagrams(ctx, opts)
	a := &App{
		diagrams: d,
		client:   c,
		logErr: func(msg string, err error) {
			logging.From(ctx).Error(msg, "error", err)
		},
		styles: newStyles(stylesTheme, d),
		opts:   opts,
		screen: screenInbox,
		width:  designWidth,
		height: designHeight,
	}
	a.do = func(work func(ctx context.Context) tea.Msg) tea.Cmd {
		return func() tea.Msg {
			a.mu.Lock()
			if a.closed {
				a.mu.Unlock()
				return stoppedMsg{}
			}
			a.wg.Add(1)
			a.mu.Unlock()
			defer a.wg.Done()
			msg, err := guard.Call(func() (tea.Msg, error) { return work(ctx), nil })
			if err != nil {
				return failedMsg{what: "finish that: trail crashed", err: err}
			}
			return msg
		}
	}
	open, hangUp := context.WithCancel(ctx)
	a.hangUp = hangUp
	a.startTerminal = func(args []string, opts terminal.Options) (*terminal.Terminal, error) {
		return terminal.Start(open, &a.wg, args, opts)
	}
	a.discuss = func(m SessionMessage) error { return opts.Discuss(open, m) }
	a.openChat = func(m SessionMessage) error { return opts.OpenChat(open, m) }
	a.inbox.all = opts.Page
	names, err := listThemes(opts.ThemeFiles)
	if err != nil {
		a.fail("list the themes", err)
	}
	a.settings.themes = names
	if opts.Review != nil {
		a.screen = screenReview
		a.review = newReview(*opts.Review, opts)
	} else if opts.Folder != "" {
		a.screen = screenReview
	}
	return a
}

// Close ends the session with the server and waits for the connection and
// in-flight commands to wind down.
func (a *App) Close() error {
	err := a.client.close()
	a.mu.Lock()
	a.closed = true
	a.mu.Unlock()
	a.hangUp()
	a.wg.Wait()
	return err
}

// request sends one request to the server.
func (a *App) request(ctx context.Context, method string, params, out any) error {
	return a.client.call(ctx, method, params, out)
}

type (
	readyMsg struct{}
	// failedMsg shows an error; what is as in fail.
	failedMsg struct {
		what string
		err  error
	}
	noteMsg    notification
	stoppedMsg struct{}
	// noticeMsg says what was done, and warningMsg that a key had nothing to
	// do.
	noticeMsg  string
	warningMsg string
)

func (a *App) Init() tea.Cmd {
	return tea.Batch(a.do(a.start), a.listen(), a.awaitDiagrams(), a.loadInbox(), a.tick())
}

func (a *App) start(ctx context.Context) tea.Msg {
	err := a.request(ctx, protocol.MethodInitialize, protocol.InitializeParams{
		ProtocolVersion: protocol.Current,
		Client:          protocol.Peer{Name: "trail", Version: a.opts.Version},
	}, nil)
	if err != nil {
		return failedMsg{what: "start the server session", err: err}
	}
	return readyMsg{}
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
	if cmd, ok := a.updateEditor(msg); ok {
		return a, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		a.resizeEditor()
		return a, nil
	case tea.KeyMsg:
		return a, a.key(msg)
	case tea.MouseMsg:
		return a, a.mouse(msg)
	case PageMouse:
		return a, a.pageMouse(msg)
	case PageLook:
		a.look(msg)
		return a, nil
	case PageFinding:
		return a, a.pageFinding(msg)
	case AgentAsk:
		return a, a.agentAsks(msg)
	case suggestedMsg:
		return a, a.suggested(msg)
	case readyMsg:
		if a.review != nil {
			if a.opts.Folder != "" {
				return a, tea.Batch(a.openReview(), a.folderTick())
			}
			return a, a.openReview()
		}
		if a.opts.Folder != "" {
			return a, a.startFolder()
		}
		return a, nil
	case failedMsg:
		a.fail(msg.what, msg.err)
		if a.review != nil && a.review.opened == nil {
			a.review.err = msg.err
		}
		return a, nil
	case noticeMsg:
		a.done(string(msg))
		return a, nil
	case warningMsg:
		a.warn(string(msg))
		return a, nil
	case chatOpenedMsg:
		if msg.err != nil {
			a.fail("open its chat", msg.err)
		}
		return a, nil
	case noteMsg:
		cmd, sizing := a.sizeNote(notification(msg))
		if !sizing && a.review != nil {
			a.review.note(a, notification(msg))
			cmd = a.noteFolder(notification(msg))
		}
		return a, tea.Batch(cmd, a.listen())
	case stoppedMsg:
		return a, nil
	case diagramsWantedMsg:
		return a, tea.Batch(a.drawDiagrams(), a.awaitDiagrams())
	case diagramMsg:
		a.gotDiagram(msg)
		return a, nil
	case pollsMsg:
		if msg.err != nil {
			a.fail("read the last polls", msg.err)
			return a, nil
		}
		a.settings.polls = map[string]store.Poll{}
		for _, p := range msg.polls {
			a.settings.polls[p.Host] = p
		}
		return a, nil
	}
	if cmd, ok := a.updateSizes(msg); ok {
		return a, cmd
	}
	if cmd, ok := a.updateFolder(msg); ok {
		return a, cmd
	}
	if cmd, ok := a.updateInbox(msg); ok {
		return a, cmd
	}
	if a.review != nil {
		return a, a.review.update(a, msg)
	}
	return a, nil
}

func (a *App) key(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	if k != a.quitAsked {
		a.quitAsked = ""
	}
	if k == "ctrl+c" {
		return a.quit(k)
	}
	a.notice = message{}
	a.pointer.held = ""
	if a.messages != nil {
		return a.messagesKey(msg)
	}
	if k == "esc" && len(a.errors) > 0 && a.textBox() == nil {
		a.errors = nil
		return nil
	}
	if a.help != nil {
		a.helpKey(msg)
		return nil
	}
	held := a.gHeld
	a.gHeld = k == "g" && a.keys.pending() == ""
	if held && k == "m" && !a.typing() {
		a.keys.reset()
		a.openMessages()
		return nil
	}
	if held && k == "w" && a.opts.Folder != "" && !a.typing() {
		a.keys.reset()
		return a.folderKey()
	}
	if held && k == "p" && a.hasChat() && a.screen == screenReview && a.review != nil && a.review.opened != nil && !a.typing() {
		a.keys.reset()
		return a.review.canvasKey(a)
	}
	if held && a.opts.OpenChat != nil && !a.typing() {
		switch {
		case k == "c":
			a.keys.reset()
			return a.chatKey()
		case k == "f" && a.screen == screenReview && a.review != nil && a.review.opened != nil:
			a.keys.reset()
			return a.review.fixKey(a)
		}
	}
	if held && (k == "t" || k == "T") && !a.typing() {
		a.keys.reset()
		if k == "t" {
			a.switchScreen(a.step(1))
		} else {
			a.switchScreen(a.step(-1))
		}
		return a.entered()
	}
	if !a.typing() {
		if sc, ok := altScreens[k]; ok {
			a.keys.reset()
			a.switchScreen(sc)
			return a.entered()
		}
		if isBack(k) && a.keys.pending() == "" {
			return a.back(k)
		}
		if name, panes := a.layout(); a.moveFocus(name, panes, k) {
			a.keys.reset()
			if a.screen == screenReview && a.review != nil && name == "workbench" {
				if f, _ := a.focusOf(name, panes); f.name == "review" {
					a.review.wb.inDiff = false
				} else if a.review.diffFocused(a) {
					return a.review.markSeen(a)
				}
			}
			return nil
		}
	}
	if a.screen == screenReview && a.review != nil {
		cmd, handled := a.review.key(a, msg)
		if handled {
			return cmd
		}
	}
	if a.screen == screenInbox {
		if a.inboxSearch != nil {
			return a.inboxSearchKey(msg)
		}
		if cmd, handled := a.inboxKey(k); handled {
			return cmd
		}
	}
	if a.screen == screenSettings {
		if cmd, handled := a.settingsKey(msg); handled {
			return cmd
		}
	}
	if k == "?" {
		a.help = &help{}
	}
	return nil
}

// altScreens are the keys that pick a screen from anywhere. Bare digits
// belong to the screen: its sidebar's items, or a count.
var altScreens = map[string]screen{
	"alt+1": screenInbox,
	"alt+2": screenReview,
	"alt+3": screenSettings,
}

// switchScreen shows sc, remembering where it came from for back and
// entered.
func (a *App) switchScreen(sc screen) {
	if sc != a.screen {
		a.entering = true
		a.remember(a.screen, sc)
	}
	a.screen = sc
}

// entered runs what a screen needs when it is switched to.
func (a *App) entered() tea.Cmd {
	if !a.entering {
		return nil
	}
	a.entering = false
	if a.screen == screenSettings {
		return a.loadPolls()
	}
	return nil
}

// typing reports whether a text box has the keys.
func (a *App) typing() bool {
	r := a.review
	return a.inboxSearch != nil || a.settings.input != nil || a.settings.area != nil ||
		a.screen == screenReview && r != nil && r.popup != nil
}

// textBox is the box being typed in on screen, or nil.
func (a *App) textBox() *textBox {
	switch {
	case a.messages != nil:
		return nil
	case a.help != nil:
		return a.help.filter
	case a.screen == screenInbox && a.inboxSearch != nil:
		return a.inboxSearch.text
	case a.screen == screenSettings && a.settings.area != nil:
		return a.settings.area
	case a.screen == screenSettings:
		return a.settings.input
	case a.screen == screenReview && a.review != nil && a.review.popup != nil:
		return a.review.popup.text
	}
	return nil
}

// layout names the boxes of what's on screen, for moving the focus.
func (a *App) layout() (string, []pane) {
	if a.screen == screenInbox && a.opts.Store != nil {
		return "inbox", inboxPanes
	}
	if a.screen == screenSettings {
		return "settings", settingsPanes
	}
	if r := a.review; a.screen == screenReview && r != nil && r.opened != nil {
		return "workbench", r.workbenchPanes(a)
	}
	return "", nil
}

func (a *App) step(by int) screen {
	for i, s := range screens {
		if s == a.screen {
			return screens[(i+by+len(screens))%len(screens)]
		}
	}
	return screenInbox
}

func decode(n notification, out any) error {
	if err := json.Unmarshal(n.params, out); err != nil {
		return fmt.Errorf("decoding %s: %w", n.method, err)
	}
	return nil
}
