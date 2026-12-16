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

[[host]]
name = "github.acme.internal"
poll = "5m"
ai = true

[[host.repo]]
name = "accounts/api"
watch = "involved"
notify = ["replies"]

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
		{name: "sidebar narrower than its names", toml: "[review]\nsidebar_width = 10", want: "review.sidebar_width"},
		{name: "negative graph limit", toml: "[graph]\nlimit = -1", want: "graph.limit"},
		{name: "env without a variable", toml: "[[host]]\nname = \"a\"\nsign_in = \"env\"", want: "token_env"},
		{name: "variable without env", toml: "[[host]]\nname = \"a\"\ntoken_env = \"A_PAT\"", want: "sign_in = \"env\""},
		{name: "host with a scheme", toml: "[[host]]\nname = \"https://github.acme.internal\"", want: "without https://"},
		{name: "host with a path", toml: "[[host]]\nname = \"github.acme.internal/acme\"", want: "without https://"},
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
