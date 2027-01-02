package config_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
)

const example = `
theme = "solarized-light"

[ai]
agent = "claude"
instructions = """
Look hard at error handling.
Don't praise."""

[review]
layout = "side-by-side"
ignore = ["*.pb.go"]

[inbox]
ignore_labels = ["dependencies"]

[[host]]
name = "github.acme.internal"
poll = "5m"
ai = true

[[host.repo]]
name = "accounts/api"
watch = "involved"
notify = ["replies"]
ignore_authors = ["release-bot"]

[[host]]
name = "github.com"
sign_in = "keychain"
`

func TestParse(t *testing.T) {
	t.Parallel()

	c, err := config.Parse([]byte(example))

	require.NoError(t, err)
	assert.Equal(t, "solarized-light", c.Theme)
	assert.Equal(t, config.AgentClaude, c.AI.Agent)
	assert.Equal(t, "Look hard at error handling.\nDon't praise.", c.AI.Instructions)
	assert.Equal(t, config.LayoutSideBySide, c.Review.Layout)
	require.Len(t, c.Hosts, 2)
	acme, gh := c.Hosts[0], c.Hosts[1]
	assert.Equal(t, 5*time.Minute, acme.PollEvery())
	assert.Equal(t, config.SignInGH, acme.SignInWith(), "gh unless set")
	assert.True(t, acme.AI)
	require.Len(t, acme.Repos, 1)
	assert.Equal(t, config.WatchInvolved, acme.Repos[0].WatchWhat())
	assert.True(t, acme.Repos[0].Notifies(config.NotifyReplies))
	assert.False(t, acme.Repos[0].Notifies(config.NotifyPushes))
	assert.Equal(t, config.DefaultPoll, gh.PollEvery())
	assert.Equal(t, config.SignInKeychain, gh.SignInWith())
	assert.False(t, gh.AI, "no AI unless the host allows it")
	assert.Equal(t, config.DefaultGraphLimit, c.GraphLimit())
	assert.Equal(t, config.DefaultEditorSize, c.EditorSize())
}

func TestParse_Rejects(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		toml string
		want string
	}{
		{name: "unknown key", toml: "colour = \"red\"", want: "unknown key colour"},
		{name: "host without a name", toml: "[[host]]\npoll = \"5m\"", want: "without a name"},
		{name: "host twice", toml: "[[host]]\nname = \"a\"\n[[host]]\nname = \"a\"", want: "host a twice"},
		{name: "polling too often", toml: "[[host]]\nname = \"a\"\npoll = \"5s\"", want: "more often"},
		{name: "unreadable duration", toml: "[[host]]\nname = \"a\"\npoll = \"soon\"", want: "duration"},
		{name: "unknown sign in", toml: "[[host]]\nname = \"a\"\nsign_in = \"ssh\"", want: "sign_in"},
		{name: "repository twice", toml: "[[host]]\nname = \"a\"\n[[host.repo]]\nname = \"o/r\"\n[[host.repo]]\nname = \"o/r\"", want: "unique"},
		{name: "unknown watch", toml: "[[host]]\nname = \"a\"\n[[host.repo]]\nname = \"o/r\"\nwatch = \"some\"", want: "watch must be"},
		{name: "unknown notify", toml: "[[host]]\nname = \"a\"\n[[host.repo]]\nname = \"o/r\"\nnotify = [\"emails\"]", want: "notify takes"},
		{name: "unknown agent", toml: "[ai]\nagent = \"gpt\"", want: "ai.agent"},
		{name: "unknown layout", toml: "[review]\nlayout = \"split\"", want: "review.layout"},
		{name: "unknown place for the path", toml: "[review]\npath_at = \"right\"", want: "review.path_at"},
		{name: "sidebar narrower than its names", toml: "[review]\nsidebar_width = 10", want: "review.sidebar_width"},
		{name: "negative graph limit", toml: "[graph]\nlimit = -1", want: "graph.limit"},
		{name: "editor too small to use", toml: "[editor]\nsize = 20", want: "editor.size"},
		{name: "editor bigger than the screen", toml: "[editor]\nsize = 101", want: "editor.size"},
		{name: "env without a variable", toml: "[[host]]\nname = \"a\"\nsign_in = \"env\"", want: "token_env"},
		{name: "variable without env", toml: "[[host]]\nname = \"a\"\ntoken_env = \"A_PAT\"", want: "sign_in = \"env\""},
		{name: "host with a scheme", toml: "[[host]]\nname = \"https://github.acme.internal\"", want: "without https://"},
		{name: "host with a path", toml: "[[host]]\nname = \"github.acme.internal/acme\"", want: "without https://"},
		{name: "bad inbox title glob", toml: "[inbox]\nignore_titles = [\"dep([\"]", want: "inbox.ignore_titles"},
		{name: "bad repository title glob", toml: "[[host]]\nname = \"a\"\n[[host.repo]]\nname = \"o/r\"\nignore_titles = [\"[\"]", want: "a/o/r: ignore_titles"},
		{name: "unusable variable name", toml: "[[host]]\nname = \"a\"\nsign_in = \"env\"\ntoken_env = \"a pat\"", want: "token_env"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := config.Parse([]byte(tt.toml))

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestInbox_For(t *testing.T) {
	t.Parallel()
	c, err := config.Parse([]byte(`
[inbox]
ignore_titles = ["dep(*", "chore(deps):*", '*\[WIP\]*']
ignore_labels = ["dependencies"]
ignore_authors = ["dependabot[bot]"]

[[host]]
name = "h"

[[host.repo]]
name = "o/api"
ignore_titles = ["release(*"]
ignore_labels = ["no-review"]
ignore_authors = ["release-bot"]

[[host.repo]]
name = "o/web"
`))
	require.NoError(t, err)
	api, web := c.Inbox.For(c.Hosts[0].Repos[0]), c.Inbox.For(c.Hosts[0].Repos[1])
	tests := []struct {
		name   string
		title  string
		author string
		labels []string
		api    bool
		web    bool
	}{
		{name: "global title glob", title: "dep(go): bump x", api: true, web: true},
		{name: "title glob across a slash", title: "chore(deps): bump golang.org/x/net", api: true, web: true},
		{name: "title case-insensitive", title: "DEP(go): bump", api: true, web: true},
		{name: "escaped bracket", title: "Add login [wip]", api: true, web: true},
		{name: "brackets not in the title", title: "Add login wip"},
		{name: "global label", title: "x", labels: []string{"bug", "Dependencies"}, api: true, web: true},
		{name: "global author", title: "x", author: "Dependabot[bot]", api: true, web: true},
		{name: "repository title", title: "release(1.2)", api: true},
		{name: "repository label", title: "x", labels: []string{"no-review"}, api: true},
		{name: "repository author", title: "x", author: "release-bot", api: true},
		{name: "nothing matches", title: "Store user emails", author: "marta", labels: []string{"bug"}},
		{name: "label is exact", title: "x", labels: []string{"dependencies-later"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.api, api.Drops(tt.title, tt.author, tt.labels), "o/api")
			assert.Equal(t, tt.web, web.Drops(tt.title, tt.author, tt.labels), "o/web")
		})
	}
}

// A host can read its token from an environment variable the config names.
func TestParse_TokenFromTheEnvironment(t *testing.T) {
	t.Parallel()

	c, err := config.Parse([]byte("[[host]]\nname = \"github.acme.internal\"\nsign_in = \"env\"\ntoken_env = \"ACME_GITHUB_PAT\"\n"))

	require.NoError(t, err)
	require.Len(t, c.Hosts, 1)
	assert.Equal(t, config.SignInEnv, c.Hosts[0].SignInWith())
	assert.Equal(t, "ACME_GITHUB_PAT", c.Hosts[0].TokenEnv)
}

func TestSaveAndLoad(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "trail", "config.toml")
	want, err := config.Parse([]byte(example))
	require.NoError(t, err)

	missing, err := config.Load(path)
	require.NoError(t, err)
	require.NoError(t, config.Save(path, want))
	got, err := config.Load(path)

	require.NoError(t, err)
	assert.Equal(t, config.Config{}, missing, "no file is an empty config")
	assert.Equal(t, want, got)
	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file is left behind")
}

func TestSave_RefusesAnInvalidConfig(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.toml")

	err := config.Save(path, config.Config{Hosts: []config.Host{{}}})

	require.Error(t, err)
	assert.NoFileExists(t, path)
}

func TestParse_AIModelAndThinking(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		toml    string
		wantErr string
		model   string
		think   config.Thinking
	}{
		{
			name:  "valid model and thinking",
			toml:  "[ai]\nagent = \"pi\"\nmodel = \"gateway/heavy-1\"\nthinking = \"high\"\n",
			model: "gateway/heavy-1",
			think: config.ThinkingHigh,
		},
		{
			name:    "invalid thinking",
			toml:    "[ai]\nagent = \"pi\"\nthinking = \"turbo\"\n",
			wantErr: "ai.thinking must be",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := config.Parse([]byte(tt.toml))
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.model, got.AI.Model)
			assert.Equal(t, tt.think, got.AI.Thinking)
		})
	}
}

func TestConfig_RunsBuild(t *testing.T) {
	t.Parallel()
	c, err := config.Parse([]byte(`
[[host]]
name = "github.com"

[[host.repo]]
name = "o/api"
run_build = true

[[host.repo]]
name = "o/web"

[[host]]
name = "github.acme.internal"

[[host.repo]]
name = "o/api"
run_build = false
`))
	require.NoError(t, err)
	tests := []struct {
		name string
		host string
		repo string
		want bool
	}{
		{name: "turned on", host: "github.com", repo: "o/api", want: true},
		{name: "in another case", host: "GitHub.com", repo: "O/API", want: true},
		{name: "not said", host: "github.com", repo: "o/web", want: true},
		{name: "turned off on another host", host: "github.acme.internal", repo: "o/api"},
		{name: "a repository the config doesn't list", host: "github.com", repo: "o/new"},
		{name: "a host the config doesn't list", host: "ghe.test", repo: "o/api"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, c.RunsBuild(tt.host, tt.repo))
		})
	}
}
