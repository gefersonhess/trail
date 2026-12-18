//go:build integration

package tui_test

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/tui"
)

// docsRepo is a repository whose feature branch only changes Markdown, so
// the review has no paths.
func docsRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
	}
	write := func(name, text string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	}
	git("init", "-q", "-b", "main")
	write("README.md", "# Shop\n\nThe shop sells **hats**.\n\n- red\n- blue\n")
	write("docs/guide.md", "# Guide\n\nRead this first.\n")
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "feature")
	write("README.md", "# Shop\n\nThe shop sells **hats** and scarves.\n\n- red\n- blue\n\n```mermaid\ngraph LR\nOrder --> Ship\n```\n\n"+
		"![shot](docs/shot.png)\n\n![remote](https://example.com/a.png)\n\n![up](../up.png)\n")
	var pic bytes.Buffer
	require.NoError(t, png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 64, 32))))
	write("docs/shot.png", pic.String())
	write("docs/guide.md", "# Guide\n\nRead this second.\n")
	git("add", "-A")
	git("commit", "-q", "-m", "docs")
	return dir
}

func TestReview_Markdown(t *testing.T) {
	t.Parallel()
	off := false
	tests := []struct {
		name   string
		render *bool
		keys   string
		want   []string
		absent []string
	}{
		{
			name:   "a changed paragraph shows its old version over its new one, rendered",
			want:   []string{"README.md · rendered", "The shop sells hats.", "The shop sells hats and scarves.", "│ Order ├"},
			absent: []string{"**hats**", "```mermaid"},
		},
		{
			name:   "p shows the source",
			keys:   "p",
			want:   []string{"The shop sells **hats** and scarves.", "```mermaid"},
			absent: []string{"README.md · rendered"},
		},
		{
			name:   "with render_markdown off the source shows",
			render: &off,
			want:   []string{"The shop sells **hats** and scarves."},
			absent: []string{"README.md · rendered"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := config.Config{Review: config.Review{RenderMarkdown: tt.render}}
			tm := run(t, tui.Options{
				Theme: themeNamed(t, "solarized-dark"), Version: "test", Config: cfg,
				Review: &tui.Review{Repo: docsRepo(t), Base: "main", Head: "feature"},
			})
			waitForText(t, tm, "○ README.md")
			tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
			waitForText(t, tm, "Read this second")
			tm.Send(runes("]s"))
			if tt.keys != "" {
				waitForText(t, tm, "hats")
				tm.Send(runes(tt.keys))
			}
			waitForAll(t, tm, tt.want...)
			view := ansi.Strip(quit(t, tm))
			for _, a := range tt.absent {
				assert.NotContains(t, view, a)
			}
		})
	}
}

// TestReview_FileTree checks that a review with no paths lists its files as
// a tree, folders first, with what each file adds and removes.
func TestReview_FileTree(t *testing.T) {
	t.Parallel()
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: docsRepo(t), Base: "main", Head: "feature"},
	})
	waitForAll(t, tm, "▾ files", "▾ docs/", "○ guide.md", "○ README.md")
	view := ansi.Strip(quit(t, tm))
	assert.Regexp(t, regexp.MustCompile(`○ guide\.md\s+\+1 −1`), view)
	assert.Regexp(t, regexp.MustCompile(`○ README\.md\s+\+12 −1`), view)
	assert.Less(t, strings.Index(view, "docs/"), strings.Index(view, "README.md"), "a folder comes before the files beside it")
}

// TestReview_MarkdownImages checks that a Markdown file's own images go to
// a terminal with graphics and are drawn over placeholder cells, and that
// remote images and ones outside the repository only name why they aren't.
func TestReview_MarkdownImages(t *testing.T) {
	t.Parallel()
	read, write, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, read.Close()) })
	g := tui.NewGraphics(write)
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Graphics: g,
		Review: &tui.Review{Repo: docsRepo(t), Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "○ README.md")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "Read this second")
	tm.Send(runes("]s"))
	waitForAll(t, tm, "\U0010EEEE", "▣ remote · example.com, not loaded", "▣ up · outside the repository")
	quit(t, tm)

	_, err = g.Write(nil)
	require.NoError(t, err)
	require.NoError(t, g.Clear())
	require.NoError(t, write.Close())
	sent, err := io.ReadAll(read)
	require.NoError(t, err)
	assert.Contains(t, string(sent), "a=t,f=100,t=d,")
	assert.Contains(t, string(sent), "a=p,U=1,")
	assert.Equal(t, 1, strings.Count(string(sent), "a=p,U=1,"), "only the repository's image is sent")
	assert.Contains(t, string(sent), "a=d,d=I,", "Clear frees it")
}

// TestReview_MarkdownComment checks that a comment made on a rendered row
// lands on the source line the row came from.
func TestReview_MarkdownComment(t *testing.T) {
	t.Parallel()
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: docsRepo(t), Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "○ README.md")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "Read this second")
	tm.Send(runes("]s"))
	waitForText(t, tm, "README.md · rendered")
	tm.Send(runes("j"))
	tm.Send(runes("j"))
	tm.Send(runes("c"))
	tm.Send(runes("c"))
	tm.Type("scarves are new")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "· line 3 · not sent")
	quit(t, tm)
}
