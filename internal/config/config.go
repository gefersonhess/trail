// Package config reads and writes trail's settings file,
// $XDG_CONFIG_HOME/trail/config.toml: the GitHub hosts and repositories trail
// watch follows, and the app's own settings.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const (
	// DefaultPoll is how often a host is polled unless its config says.
	DefaultPoll = 2 * time.Minute
	// minPoll keeps a typo from spending a host's rate limit in minutes.
	minPoll = 30 * time.Second
	// DefaultGraphLimit is how many functions the change graph draws before
	// it falls back to the tree.
	DefaultGraphLimit = 30
	// DefaultEditorSize is how much of the screen's width and height the
	// floating editor takes, in percent: the review stays in view around it.
	DefaultEditorSize = 90
	// minEditorSize keeps room for a few lines of code on a small screen.
	minEditorSize = 30
)

type SignIn string

const (
	// SignInGH asks `gh auth token --hostname <host>`.
	SignInGH SignIn = "gh"
	// SignInKeychain reads the system keychain: secret-tool on Linux,
	// security on macOS, under service "trail" and the host as account.
	SignInKeychain SignIn = "keychain"
	// SignInEnv reads the environment variable the host's token_env names,
	// once, when trail starts.
	SignInEnv SignIn = "env"
)

type Watch string

const (
	// WatchAll follows every open pull request of the repository.
	WatchAll Watch = "all"
	// WatchInvolved follows only those you wrote, review or commented on.
	WatchInvolved Watch = "involved"
)

type Notify string

const (
	NotifyRequests Notify = "requests"
	NotifyReplies  Notify = "replies"
	NotifyPushes   Notify = "pushes"
	// NotifyNone, alone, is for a repository that is only listed.
	NotifyNone Notify = "none"
)

type Agent string

const (
	AgentNone   Agent = ""
	AgentClaude Agent = "claude"
	AgentPi     Agent = "pi"
)

type Layout string

// SidebarMin is the narrowest a sidebar can be: a section name and its count.
const SidebarMin = 24

const (
	LayoutUnified    Layout = "unified"
	LayoutSideBySide Layout = "side-by-side"
)

type Config struct {
	Theme  string `toml:"theme,omitempty"`
	AI     AI     `toml:"ai,omitempty"`
	Graph  Graph  `toml:"graph,omitempty"`
	Editor Editor `toml:"editor,omitempty"`
	Review Review `toml:"review,omitempty"`
	Inbox  Inbox  `toml:"inbox,omitempty"`
	Hosts  []Host `toml:"host,omitempty"`
}

// Inbox holds the ignore rules every repository shares.
type Inbox struct {
	Ignore
}

// Ignore leaves pull requests out of trail watch: titles by glob, labels
// and authors by name, all case-insensitive.
type Ignore struct {
	Titles  []string `toml:"ignore_titles,omitempty"`
	Labels  []string `toml:"ignore_labels,omitempty"`
	Authors []string `toml:"ignore_authors,omitempty"`
	// Categories leaves out whole discussion categories, such as
	// Announcements.
	Categories []string `toml:"ignore_categories,omitempty"`
}

type Thinking string

const (
	ThinkingDefault Thinking = ""
	ThinkingOff     Thinking = "off"
	ThinkingMinimal Thinking = "minimal"
	ThinkingLow     Thinking = "low"
	ThinkingMedium  Thinking = "medium"
	ThinkingHigh    Thinking = "high"
	ThinkingXHigh   Thinking = "xhigh"
	ThinkingMax     Thinking = "max"
)

type AI struct {
	Agent Agent `toml:"agent,omitempty"`
	// Model overrides the agent's default model; empty uses the agent's own.
	Model string `toml:"model,omitempty"`
	// Thinking overrides the reasoning level; empty uses the agent's own.
	Thinking Thinking `toml:"thinking,omitempty"`
	// Instructions replace the review prompt's opening; empty keeps trail's.
	Instructions string `toml:"instructions,omitempty"`
}

type Graph struct {
	Limit int `toml:"limit,omitempty"`
}

type Editor struct {
	Size int `toml:"size,omitempty"`
}

// Place is where the review screen draws the call path.
type Place string

const (
	PlaceLeft   Place = "left"
	PlaceTop    Place = "top"
	PlaceBottom Place = "bottom"
)

type Review struct {
	Layout        Layout `toml:"layout,omitempty"`
	FoldUnchanged *bool  `toml:"fold_unchanged,omitempty"`
	SeenOnScroll  *bool  `toml:"seen_on_scroll,omitempty"`
	// LineTint draws a changed line on a red or green background, not only
	// its changed tokens. Off unless the config says so.
	LineTint *bool `toml:"line_tint,omitempty"`
	// RenderMarkdown opens a Markdown file rendered, its changed blocks
	// marked, rather than as source. On unless the config says otherwise.
	RenderMarkdown *bool `toml:"render_markdown,omitempty"`
	// Images draws diagrams and the pictures a Markdown file shows, in a
	// terminal that has the kitty graphics protocol. On unless the config says otherwise.
	Images *bool `toml:"images,omitempty"`
	// SidebarWidth is the review screen's sidebar in columns; 0 sizes it to
	// the window.
	SidebarWidth int `toml:"sidebar_width,omitempty"`
	// PathAt and PathAtSideBySide are where the review's call path is, for
	// each layout; empty is left for unified and top for side by side.
	PathAt           Place `toml:"path_at,omitempty"`
	PathAtSideBySide Place `toml:"path_at_side_by_side,omitempty"`
	// JumpHints marks where ]c, ]s, ]] and their backward keys land. On
	// unless the config says otherwise.
	JumpHints   *bool    `toml:"jump_hints,omitempty"`
	CommentKind string   `toml:"comment_kind,omitempty"`
	Ignore      []string `toml:"ignore,omitempty"`
}

type Host struct {
	Name   string `toml:"name"`
	SignIn SignIn `toml:"sign_in,omitempty"`
	// TokenEnv names the environment variable holding the host's token,
	// for sign_in = "env".
	TokenEnv string   `toml:"token_env,omitempty"`
	Poll     Duration `toml:"poll,omitempty"`
	// AI allows sending this host's code to the AI agent. Off unless the
	// config says so: an on-prem host's code may not be allowed to leave.
	AI    bool   `toml:"ai,omitempty"`
	Repos []Repo `toml:"repo,omitempty"`
}

type Repo struct {
	Name   string   `toml:"name"`
	Watch  Watch    `toml:"watch,omitempty"`
	Notify []Notify `toml:"notify,omitempty"`
	// Drafts lists the repository's draft pull requests. On unless the
	// config says otherwise.
	Drafts *bool `toml:"drafts,omitempty"`
	// Discussions follows the repository's GitHub Discussions too. Off
	// unless the config says so (ADR 0026).
	Discussions *bool `toml:"discussions,omitempty"`
	// RunBuild lets a review run the repository's own build, which is code
	// from the pull request. On unless the config says otherwise (ADR 0034).
	RunBuild *bool `toml:"run_build,omitempty"`
	Ignore
}

// Duration is a time.Duration written as "2m" or "90s".
type Duration struct{ time.Duration }

func (d Duration) MarshalText() ([]byte, error) {
	return []byte(d.String()), nil
}

func (d *Duration) UnmarshalText(text []byte) error {
	parsed, err := time.ParseDuration(string(text))
	if err != nil {
		return fmt.Errorf("parsing duration: %w", err)
	}
	d.Duration = parsed
	return nil
}

var errInvalid = errors.New("invalid config")

// Path is where the config lives: $XDG_CONFIG_HOME/trail/config.toml, or
// ~/.config/trail/config.toml.
func Path() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "trail", "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home directory: %w", err)
	}
	return filepath.Join(home, ".config", "trail", "config.toml"), nil
}

// Load reads the config at path. A missing file is an empty config.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the path is the reviewer's own config file.
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("reading the config: %w", err)
	}
	return Parse(data)
}

// Parse reads a config and checks it. Unknown keys are an error, so a typo
// doesn't silently do nothing.
// envName is what a shell accepts as a variable's name.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func Parse(data []byte) (Config, error) {
	var c Config
	meta, err := toml.Decode(string(data), &c)
	if err != nil {
		return Config{}, fmt.Errorf("parsing the config: %w", err)
	}
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		return Config{}, fmt.Errorf("%w: unknown key %s", errInvalid, undecoded[0])
	}
	if err := c.check(); err != nil {
		return Config{}, err
	}
	return c, nil
}

func (c Config) check() error {
	seen := map[string]bool{}
	for _, h := range c.Hosts {
		switch {
		case h.Name == "":
			return fmt.Errorf("%w: a host without a name", errInvalid)
		case strings.Contains(h.Name, "/"):
			return fmt.Errorf("%w: host %s: name is the host alone, such as github.acme.internal, without https:// or a path", errInvalid, h.Name)
		case seen[h.Name]:
			return fmt.Errorf("%w: host %s twice", errInvalid, h.Name)
		case h.Poll.Duration != 0 && h.Poll.Duration < minPoll:
			return fmt.Errorf("%w: host %s polls more often than every %s", errInvalid, h.Name, minPoll)
		}
		seen[h.Name] = true
		switch h.SignIn {
		case "", SignInGH, SignInKeychain:
			if h.TokenEnv != "" {
				return fmt.Errorf("%w: host %s: token_env needs sign_in = \"env\"", errInvalid, h.Name)
			}
		case SignInEnv:
			if !envName.MatchString(h.TokenEnv) {
				return fmt.Errorf("%w: host %s: sign_in = \"env\" needs token_env, a variable name such as ACME_GITHUB_PAT", errInvalid, h.Name)
			}
		default:
			return fmt.Errorf("%w: host %s: sign_in must be gh, keychain or env", errInvalid, h.Name)
		}
		repos := map[string]bool{}
		for _, r := range h.Repos {
			if r.Name == "" || repos[r.Name] {
				return fmt.Errorf("%w: host %s: repository names must be set and unique", errInvalid, h.Name)
			}
			repos[r.Name] = true
			switch r.Watch {
			case "", WatchAll, WatchInvolved:
			default:
				return fmt.Errorf("%w: %s/%s: watch must be all or involved", errInvalid, h.Name, r.Name)
			}
			for _, n := range r.Notify {
				if !slices.Contains([]Notify{NotifyRequests, NotifyReplies, NotifyPushes, NotifyNone}, n) {
					return fmt.Errorf("%w: %s/%s: notify takes requests, replies and pushes, or none", errInvalid, h.Name, r.Name)
				}
			}
			if err := r.check(); err != nil {
				return fmt.Errorf("%w: %s/%s: %w", errInvalid, h.Name, r.Name, err)
			}
		}
	}
	if err := c.Inbox.check(); err != nil {
		return fmt.Errorf("%w: inbox.%w", errInvalid, err)
	}
	switch c.AI.Agent {
	case AgentNone, AgentClaude, AgentPi:
	default:
		return fmt.Errorf("%w: ai.agent must be claude or pi", errInvalid)
	}
	switch c.AI.Thinking {
	case ThinkingDefault, ThinkingOff, ThinkingMinimal, ThinkingLow, ThinkingMedium, ThinkingHigh, ThinkingXHigh, ThinkingMax:
	default:
		return fmt.Errorf("%w: ai.thinking must be off, minimal, low, medium, high, xhigh or max", errInvalid)
	}
	switch c.Review.Layout {
	case "", LayoutUnified, LayoutSideBySide:
	default:
		return fmt.Errorf("%w: review.layout must be unified or side-by-side", errInvalid)
	}
	for name, at := range map[string]Place{"path_at": c.Review.PathAt, "path_at_side_by_side": c.Review.PathAtSideBySide} {
		if !slices.Contains([]Place{"", PlaceLeft, PlaceTop, PlaceBottom}, at) {
			return fmt.Errorf("%w: review.%s must be left, top or bottom", errInvalid, name)
		}
	}
	if w := c.Review.SidebarWidth; w != 0 && w < SidebarMin {
		return fmt.Errorf("%w: review.sidebar_width must be at least %d", errInvalid, SidebarMin)
	}
	if c.Graph.Limit < 0 {
		return fmt.Errorf("%w: graph.limit can't be negative", errInvalid)
	}
	if n := c.Editor.Size; n != 0 && (n < minEditorSize || n > 100) {
		return fmt.Errorf("%w: editor.size must be a percentage from %d to 100", errInvalid, minEditorSize)
	}
	return nil
}

// Save writes c to path atomically: a reader sees the old file or the new
// one, never half of it.
func Save(path string, c Config) error {
	if err := c.check(); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(c); err != nil {
		return fmt.Errorf("encoding the config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("creating the config directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.toml")
	if err != nil {
		return fmt.Errorf("creating the new config: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("writing the new config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("syncing the new config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing the new config: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replacing the config: %w", err)
	}
	return nil
}

// PollEvery is how often h is polled.
func (h Host) PollEvery() time.Duration {
	if h.Poll.Duration == 0 {
		return DefaultPoll
	}
	return h.Poll.Duration
}

// SignInWith is how h's token is found.
func (h Host) SignInWith() SignIn {
	if h.SignIn == "" {
		return SignInGH
	}
	return h.SignIn
}

// WatchWhat is which of r's pull requests are followed.
func (r Repo) WatchWhat() Watch {
	if r.Watch == "" {
		return WatchAll
	}
	return r.Watch
}

// ListsDrafts reports whether r's draft pull requests are followed.
func (r Repo) ListsDrafts() bool {
	return r.Drafts == nil || *r.Drafts
}

// FollowsDiscussions reports whether r's discussions are followed.
func (r Repo) FollowsDiscussions() bool {
	return r.Discussions != nil && *r.Discussions
}

// RunsBuild reports whether reviews of repo on host may run its build. The
// config lists the repositories the reviewer trusts, so one it doesn't list
// may not. GitHub's names ignore case.
func (c Config) RunsBuild(host, repo string) bool {
	for _, h := range c.Hosts {
		if !strings.EqualFold(h.Name, host) {
			continue
		}
		for _, r := range h.Repos {
			if strings.EqualFold(r.Name, repo) {
				return r.RunBuild == nil || *r.RunBuild
			}
		}
	}
	return false
}

// Notifies reports whether r's config asks for n. With none listed, every
// kind notifies.
func (r Repo) Notifies(n Notify) bool {
	return len(r.Notify) == 0 || slices.Contains(r.Notify, n)
}

// For is r's ignore rules: the [inbox] ones and its own.
func (i Inbox) For(r Repo) Ignore {
	return Ignore{
		Titles:     slices.Concat(i.Titles, r.Titles),
		Labels:     slices.Concat(i.Labels, r.Labels),
		Authors:    slices.Concat(i.Authors, r.Authors),
		Categories: slices.Concat(i.Categories, r.Categories),
	}
}

// Drops reports whether a pull request with this title, author and labels
// is ignored.
func (i Ignore) Drops(title, author string, labels []string) bool {
	for _, p := range i.Titles {
		if matched, _ := path.Match(titleGlob(p), titleGlob(title)); matched {
			return true
		}
	}
	for _, a := range i.Authors {
		if strings.EqualFold(a, author) {
			return true
		}
	}
	for _, l := range i.Labels {
		if slices.ContainsFunc(labels, func(name string) bool { return strings.EqualFold(l, name) }) {
			return true
		}
	}
	return false
}

// titleGlob lowercases s and hides its slashes, so path.Match's * also
// spans them: "chore(deps):*" must match "chore(deps): bump golang.org/x/net".
func titleGlob(s string) string {
	return strings.ReplaceAll(strings.ToLower(s), "/", "\x00")
}

// DropsCategory reports whether discussions in this category are ignored.
func (i Ignore) DropsCategory(category string) bool {
	return slices.ContainsFunc(i.Categories, func(c string) bool { return strings.EqualFold(c, category) })
}

func (i Ignore) check() error {
	for _, p := range i.Titles {
		if _, err := path.Match(titleGlob(p), ""); err != nil || p == "" {
			return fmt.Errorf("ignore_titles: %q is not a glob pattern", p)
		}
	}
	return nil
}

// GraphLimit is how many functions the change graph draws.
func (c Config) GraphLimit() int {
	if c.Graph.Limit == 0 {
		return DefaultGraphLimit
	}
	return c.Graph.Limit
}

// EditorSize is how much of the screen the floating editor takes, in percent.
func (c Config) EditorSize() int {
	if c.Editor.Size == 0 {
		return DefaultEditorSize
	}
	return c.Editor.Size
}

// Host finds a host by name.
func (c Config) Host(name string) (Host, bool) {
	for _, h := range c.Hosts {
		if h.Name == name {
			return h, true
		}
	}
	return Host{}, false
}
