//go:build integration

package tui_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

// shopRepo is a Go module whose feature branch changes Total, which Checkout
// calls, so gopls finds one path: Checkout to Total.
func shopRepo(t *testing.T) string {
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
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	}
	git("init", "-q", "-b", "main")
	write("go.mod", "module example.com/shop\n\ngo 1.22\n")
	write("shop.go", `package shop

// Checkout charges for the items.
func Checkout(items []int) int {
	return Total(items)
}

// Total adds the items up.
func Total(items []int) int {
	sum := 0
	for _, i := range items {
		sum += i
	}
	return sum
}
`)
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "feature")
	write("shop.go", `package shop

// Checkout charges for the items.
func Checkout(items []int) int {
	return Total(items)
}

// Total adds the items up, with tax.
func Total(items []int) int {
	sum := 0
	for _, i := range items {
		sum += i
	}
	return sum + sum/10
}
`)
	git("commit", "-q", "-am", "feature")
	return dir
}

func TestReview_CommentAndSend(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")

	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	keys(tm, "]", "c")
	tm.Send(runes("K"))
	waitForText(t, tm, "j k scroll")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	tm.Send(runes("c"))
	tm.Send(runes("q"))
	waitForText(t, tm, "question comment")
	tm.Type("does the tax round down")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "● your question · line")
	tm.Send(runes("-"))
	tm.Send(runes("S"))
	waitForText(t, tm, "┏━ comments  1 of 1 comment")
	view := quit(t, tm)

	assert.Contains(t, view, "☑ question")
	assert.Contains(t, view, "does the tax round down")
	st, err := db.ReviewState(context.Background(), store.LocalKey(repo, "main", "feature"))
	require.NoError(t, err)
	require.Len(t, st.Comments, 1)
	assert.Equal(t, store.KindQuestion, st.Comments[0].Kind)
	assert.Equal(t, "shop.go", st.Comments[0].Path)
	assert.Equal(t, store.SideBase, st.Comments[0].Side, "the first change is the deleted line")
	assert.Equal(t, 14, st.Comments[0].Line)
	assert.NotEmpty(t, st.Seen, "the change was on screen, so its hunk is seen")
}

func TestReview_ZaFoldsCommentsToTheGutter(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	keys(tm, "]", "c")
	tm.Send(runes("c"))
	tm.Send(runes("q"))
	waitForText(t, tm, "question comment")
	tm.Type("does the tax round down")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "● your question · line")
	tm.Send(runes("j"))
	tm.Send(runes("z"))
	tm.Send(runes("a"))
	waitForText(t, tm, "comments folded")
	view := ansi.Strip(quit(t, tm))

	assert.NotContains(t, view, "does the tax round down", "off the cursor's line, the comment is folded")
	assert.Regexp(t, regexp.MustCompile(`●▎\s+return sum\s+┃`), view, "the commented line keeps its ●")
}

// ⏎ in the inbox reviews the pull request in trail watch's bare clone.
func TestInbox_OpensAPullRequestInTheClone(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	bare := filepath.Join(t.TempDir(), "shop.git")
	out, err := exec.Command("git", "clone", "-q", "--bare", repo, bare).CombinedOutput()
	require.NoError(t, err, "%s", out)
	out, err = exec.Command("git", "-C", bare, "update-ref", "refs/pull/7/head", "feature").CombinedOutput()
	require.NoError(t, err, "%s", out)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(context.Background(), "h", "o/shop", []store.Pull{
		{Number: 7, Title: "Tax", BaseRef: "main", HeadSHA: "abc", Section: store.SectionRequested, Badge: "new",
			Reason: "marta answered your question thread on billing/invoice.go:18 · 1 new commit since your review"},
	}))
	asked := false
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		ClonePath: func(host, repo string) string { return bare },
		Config:    config.Config{AI: config.AI{Agent: config.AgentClaude}, Hosts: []config.Host{{Name: "h"}}},
		Agent: func(context.Context, config.AI, string) (string, error) {
			asked = true
			return "{}", nil
		},
	})
	waitForText(t, tm, "review requested")

	tm.Send(runes("2"))
	waitForText(t, tm, "Tax")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("a"))
	waitForText(t, tm, "h doesn't allow its code to go to the AI")
	view := quit(t, tm)

	assert.Contains(t, view, "billing/invoice.go:18")
	assert.Contains(t, view, "#7 Tax", "without GitHub, the review takes the inbox's title")
	p, err := db.Pull(context.Background(), "h", "o/shop", 7)
	require.NoError(t, err)
	assert.Equal(t, "abc", p.SeenHead, "opening it marks its head seen")
	assert.False(t, asked, "the host doesn't allow AI, so the agent never ran")
}

// q on the rail goes back to the inbox the review was opened from; it
// doesn't quit.
func TestInbox_QOnTheRailGoesBackToTheInbox(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	bare := filepath.Join(t.TempDir(), "shop.git")
	out, err := exec.Command("git", "clone", "-q", "--bare", repo, bare).CombinedOutput()
	require.NoError(t, err, "%s", out)
	out, err = exec.Command("git", "-C", bare, "update-ref", "refs/pull/7/head", "feature").CombinedOutput()
	require.NoError(t, err, "%s", out)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(context.Background(), "h", "o/shop", []store.Pull{
		{Number: 7, Title: "Tax", BaseRef: "main", HeadSHA: "abc", Section: store.SectionRequested, Badge: "new"},
	}))
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		ClonePath: func(host, repo string) string { return bare },
		Config:    config.Config{Hosts: []config.Host{{Name: "h"}}},
	})
	waitForText(t, tm, "review requested")
	tm.Send(runes("2"))
	waitForText(t, tm, "Tax")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "1 path through the change")

	tm.Send(runes("q"))
	waitForText(t, tm, "pull requests  ⏎ open")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "#7")
}

// A pull request opens at the commits GitHub names, not at a clone's pull
// request ref that trail watch hasn't fetched again since the branch moved.
func TestInbox_OpensAPullRequestAtItsCommits(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	bare := filepath.Join(t.TempDir(), "shop.git")
	out, err := exec.Command("git", "clone", "-q", "--bare", repo, bare).CombinedOutput()
	require.NoError(t, err, "%s", out)
	out, err = exec.Command("git", "-C", bare, "update-ref", "refs/pull/7/head", "main").CombinedOutput()
	require.NoError(t, err, "%s", out)
	out, err = exec.Command("git", "-C", bare, "rev-parse", "main", "feature").CombinedOutput()
	require.NoError(t, err, "%s", out)
	shas := strings.Fields(string(out))
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(context.Background(), "h", "o/shop", []store.Pull{
		{Number: 7, Title: "Tax", BaseRef: "main", BaseSHA: shas[0], HeadSHA: shas[1], Section: store.SectionRequested},
	}))
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		ClonePath: func(host, repo string) string { return bare },
	})
	waitForText(t, tm, "review requested")

	tm.Send(runes("2"))
	waitForText(t, tm, "Tax")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "1 path through the change")
	quit(t, tm)
}

// Coming back to a review opens its resume card: the note, the commits since
// the last review, and what the change does to the public API; r then lists
// only what changed since.
func TestReview_ResumeCard(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
		return strings.TrimSpace(string(out))
	}
	reviewed := git("rev-parse", "feature")
	f, err := os.OpenFile(filepath.Join(repo, "shop.go"), os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = f.WriteString("\n// Discount takes a tenth off.\nfunc Discount(sum int) int {\n\treturn sum - sum/10\n}\n")
	require.NoError(t, err)
	require.NoError(t, f.Close())
	git("commit", "-q", "-am", "Add a discount")
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	key := store.LocalKey(repo, "main", "feature")
	require.NoError(t, db.SaveReviewState(context.Background(), key, store.ReviewState{ReviewedHead: reviewed, Note: "check the tax rounding"}))
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})

	waitForText(t, tm, "func Discount(sum int) int")
	tm.Send(runes("e"))
	waitForText(t, tm, "ctrl+s save")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	tm.Send(runes("g"))
	tm.Send(runes("s"))
	waitForText(t, tm, "scope  Δ 1 commit since "+reviewed[:7])
	view := quit(t, tm)

	assert.Contains(t, view, "Add a discount")
	assert.Contains(t, view, "check the tax rounding")
	assert.NotContains(t, view, "Total", "the path to Total didn't change since the last review")
}

// A merge of main since the last review is no change to review again.
func TestReview_AQuietPushNeedsNothing(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
		return strings.TrimSpace(string(out))
	}
	reviewed := git("rev-parse", "feature")
	git("checkout", "-q", "main")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "ship.go"), []byte("package shop\n"), 0o600))
	git("add", "-A")
	git("commit", "-q", "-m", "Ship")
	git("checkout", "-q", "feature")
	git("merge", "-q", "--no-edit", "main")
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	key := store.LocalKey(repo, "main", "feature")
	require.NoError(t, db.SaveReviewState(context.Background(), key, store.ReviewState{ReviewedHead: reviewed}))
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "nothing this review changes")
	assert.NotContains(t, quit(t, tm), "needs you")
}

// C on the commits since the last review opens the commits pane with them
// marked, ready for ⏎.
func TestReview_SinceOpensItsCommitsMarked(t *testing.T) {
	t.Parallel()
	repo := twoCommitRepo(t)
	out, err := exec.Command("git", "-C", repo, "rev-parse", "feature^").CombinedOutput()
	require.NoError(t, err, "%s", out)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	key := store.LocalKey(repo, "main", "feature")
	require.NoError(t, db.SaveReviewState(context.Background(), key, store.ReviewState{ReviewedHead: strings.TrimSpace(string(out))}))
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "Δ 1 commit since")

	tm.Send(runes("j"))
	tm.Send(runes("C"))
	waitForText(t, tm, "2 · marking 1")
	quit(t, tm)
}

// The agent's findings stay suggestions until y makes one a draft comment of
// the reviewer's; A opens the triage workbench with a live diff preview, and i
// opens the floating Ask AI palette.
func TestReview_AskTheAI(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	prompts := make(chan string, 2)
	agent := func(_ context.Context, _ config.AI, prompt string) (string, error) {
		prompts <- prompt
		if strings.Contains(prompt, "Their question") {
			return "It rounds down: integer division.", nil
		}
		return "Here it is:\n```json\n" + `{"overview": "Total now adds a tenth as tax.", "findings": [{"severity": "question", "path": "shop.go", "line": 14, "function": "Total", "text": "Should tax round down?"}]}` + "\n```", nil
	}
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, Agent: agent,
		Config: config.Config{AI: config.AI{Agent: config.AgentClaude}},
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")

	tm.Send(runes("a"))
	waitForText(t, tm, "1 open finding (?1)")
	tm.Send(runes("A"))
	waitForText(t, tm, "return sum + sum/10")
	tm.Send(runes("n"))
	waitForText(t, tm, "── ✗ DISMISSED")
	tm.Send(runes("u"))
	waitForText(t, tm, "Should tax round down?")
	tm.Send(runes("y"))
	waitForText(t, tm, "question comment · shop.go:14")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	tm.Send(runes("i"))
	waitForText(t, tm, "ask ai")
	tm.Type("does it round?")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "It rounds down")
	quit(t, tm)

	review := <-prompts
	assert.Contains(t, review, "+   14 \treturn sum + sum/10", "the prompt carries the diff with line numbers")
	assert.Contains(t, <-prompts, "Their question: does it round?")
	st, err := db.ReviewState(context.Background(), store.LocalKey(repo, "main", "feature"))
	require.NoError(t, err)
	require.Len(t, st.Comments, 1)
	assert.Equal(t, "Should tax round down?", st.Comments[0].Body)
	assert.Equal(t, store.KindQuestion, st.Comments[0].Kind)
	assert.Equal(t, 14, st.Comments[0].Line)
	assert.Empty(t, st.Seen, "nothing the agent does marks code as read")
	require.NotNil(t, st.AI)
	assert.Equal(t, "Total now adds a tenth as tax.", st.AI.Overview)
	require.Len(t, st.AI.Asked, 1)
}

// Instructions from config.toml replace the review prompt's opening; the
// answer's format and the material stay, so the answer still parses.
func TestReview_AIInstructions(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	prompts := make(chan string, 1)
	agent := func(_ context.Context, _ config.AI, prompt string) (string, error) {
		prompts <- prompt
		return `{"overview": "Total adds tax.", "findings": []}`, nil
	}
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Agent: agent,
		Config: config.Config{AI: config.AI{Agent: config.AgentPi, Instructions: "Look only at rounding."}},
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")

	tm.Send(runes("a"))
	waitForText(t, tm, "Total adds tax.")
	quit(t, tm)

	prompt := <-prompts
	assert.True(t, strings.HasPrefix(prompt, "Look only at rounding."), "the instructions open the prompt")
	assert.NotContains(t, prompt, "Don't praise", "trail's own opening is replaced")
	assert.Contains(t, prompt, "Answer with one JSON object and nothing else")
	assert.Contains(t, prompt, "+   14 \treturn sum + sum/10")
}

// Pressing a on the overview starts the AI review in the background, shows a
// live status badge in the top bar while running, and extracts the JSON from
// the per-run marker tags even when surrounding prose contains braces.
func TestReview_AIMarkerAndBackground(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	release := make(chan struct{})
	markerRe := regexp.MustCompile(`<trail-review-json:(tr[0-9a-f]+)>`)
	agent := func(_ context.Context, ai config.AI, prompt string) (string, error) {
		assert.Equal(t, "gateway/heavy-1", ai.Model)
		assert.Equal(t, config.ThinkingHigh, ai.Thinking)
		<-release
		m := markerRe.FindStringSubmatch(prompt)
		require.Len(t, m, 2, "prompt carries a per-run marker nonce")
		nonce := m[1]
		return "Prose with {braces} before.\n" +
			"<trail-review-json:" + nonce + ">\n" +
			`{"overview": "Adds 10% tax in Total.", "findings": [{"severity": "nit", "path": "shop.go", "line": 14, "function": "Total", "text": "Document integer rounding behavior so callers know fractional cents are truncated rather than rounded to nearest."}]}` +
			"\n</trail-review-json:" + nonce + ">\nAnd trailing {braces}.", nil
	}
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Agent: agent,
		Config: config.Config{AI: config.AI{Agent: config.AgentPi, Model: "gateway/heavy-1", Thinking: config.ThinkingHigh}},
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")

	tm.Send(runes("a"))
	waitForText(t, tm, "ai reviewing (pi)…")
	close(release)
	waitForText(t, tm, "gateway/heavy-1 (high)")
	tm.Send(runes("A"))
	waitForText(t, tm, "Document integer rounding")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "return sum + sum/10")
	quit(t, tm)
}

// The box under a line asks the agent too: what was typed goes to it, about
// that line, and no comment is kept. The answer can become one.
func TestReview_AsksTheAgentFromTheCommentBox(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	prompts := make(chan string, 1)
	agent := func(_ context.Context, _ config.AI, prompt string) (string, error) {
		prompts <- prompt
		return "Integer division truncates fractional cents.", nil
	}
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Agent: agent,
		Config: config.Config{AI: config.AI{Agent: config.AgentPi}},
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	keys(tm, "]", "c")
	tm.Type("cc")
	waitForText(t, tm, "ctrl+e ask the agent")
	tm.Type("does this truncate?")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlE})
	waitForText(t, tm, "make it a comment")
	prompt := <-prompts
	assert.Contains(t, prompt, "Focused context (shop.go:14 · Total)")
	assert.Contains(t, prompt, "Their question: does this truncate?")

	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	tm.Type("A Round up?")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "comments         1 to send")
	view := ansi.Strip(quit(t, tm))
	assert.Contains(t, view, "Integer division truncates fractional cents. Round up?")
}

// Pressing i inside a path opens the floating Ask AI palette anchored to the
// current file, line, and function, and tab toggles back to the whole change.
func TestReview_AskAIFromPathWithContext(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	prompts := make(chan string, 1)
	agent := func(_ context.Context, _ config.AI, prompt string) (string, error) {
		prompts <- prompt
		return "Integer division truncates fractional cents.", nil
	}
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, Agent: agent,
		Config: config.Config{AI: config.AI{Agent: config.AgentPi}},
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	keys(tm, "]", "c")

	tm.Send(runes("i"))
	waitForText(t, tm, "shop.go:14 · Total")
	tm.Send(tea.KeyMsg{Type: tea.KeyTab})
	waitForText(t, tm, "whole change")
	tm.Send(tea.KeyMsg{Type: tea.KeyTab})
	waitForText(t, tm, "shop.go:14 · Total")
	tm.Type("does this truncate?")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "Integer division truncates")
	quit(t, tm)

	prompt := <-prompts
	assert.Contains(t, prompt, "Focused context (shop.go:14 · Total):")
	assert.Contains(t, prompt, "return sum + sum/10")
	st, err := db.ReviewState(context.Background(), store.LocalKey(repo, "main", "feature"))
	require.NoError(t, err)
	require.NotNil(t, st.AI)
	require.Len(t, st.AI.Asked, 1)
	assert.Equal(t, "shop.go:14 · Total", st.AI.Asked[0].Context)
}

// An AI error stays visible in the ai pane after it is hidden from the
// corner.
func TestReview_AIErrorStaysInPane(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	agent := func(context.Context, config.AI, string) (string, error) {
		return "", errors.New("pi: rate limit exceeded")
	}
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Agent: agent,
		Config: config.Config{AI: config.AI{Agent: config.AgentPi}},
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")

	tm.Send(runes("a"))
	waitForText(t, tm, "couldn't finish the AI review")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	screen := ansi.Strip(quit(t, tm))
	assert.NotContains(t, screen, "couldn't finish the AI review")
	assert.Contains(t, screen, "✗ asking the agent: pi: rate limit exceeded")
}

// s measures a pull request only when asked, and the inbox line keeps the
// counts.
func TestInbox_MeasuresAPullRequestOnDemand(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	bare := filepath.Join(t.TempDir(), "shop.git")
	out, err := exec.Command("git", "clone", "-q", "--bare", repo, bare).CombinedOutput()
	require.NoError(t, err, "%s", out)
	out, err = exec.Command("git", "-C", bare, "update-ref", "refs/pull/7/head", "feature").CombinedOutput()
	require.NoError(t, err, "%s", out)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(context.Background(), "h", "o/shop", []store.Pull{
		{Number: 7, Title: "Tax", BaseRef: "main", HeadSHA: "abc", Section: store.SectionRequested, Badge: "new"},
	}))
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		ClonePath: func(host, repo string) string { return bare },
	})
	waitForText(t, tm, "review requested")
	tm.Send(runes("2"))
	waitForText(t, tm, "Tax")
	before, err := db.Pull(context.Background(), "h", "o/shop", 7)
	require.NoError(t, err)

	tm.Send(runes("s"))
	waitForText(t, tm, "1p 1c 1u")
	view := quit(t, tm)

	assert.Nil(t, before.Size, "nothing is measured until asked")
	assert.Contains(t, view, "Tax", "measuring leaves the inbox on screen")
	p, err := db.Pull(context.Background(), "h", "o/shop", 7)
	require.NoError(t, err)
	require.NotNil(t, p.Size)
	assert.Equal(t, store.Size{Head: "abc", Paths: 1, Changes: 1, Untested: 1}, *p.Size)
	assert.Empty(t, p.SeenHead, "measuring isn't looking at it")
}

// The resume card's graph draws each path as a tree under a header named by
// its first change: progress marks, short names and no file paths; za folds
// the path to its header.
func TestReview_GraphTreeFolds(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	key := store.LocalKey(repo, "main", "feature")
	require.NoError(t, db.SaveReviewState(context.Background(), key, store.ReviewState{Note: "tax"}))
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "▸ 1  Total · 1 change")
	for range 5 {
		tm.Send(runes("j"))
	}
	tm.Send(runes("z"))
	tm.Send(runes("a"))
	waitForText(t, tm, "└○ Total")
	tm.Send(runes("z"))
	tm.Send(runes("a"))
	waitForText(t, tm, "▸ 1  Total · 1 change")
	view := quit(t, tm)

	assert.Contains(t, view, "▸ 1  Total · 1 change")
	assert.NotContains(t, view, "◇ Checkout", "a folded path hides its tree")
	assert.NotContains(t, view, "└○ Total", "a folded path hides its tree")
}

// A step shows its whole file the way difftastic lined it up: Checkout,
// outside the step, is still on screen; the gutter numbers both sides; only
// lines difftastic marked get - and +; and the tag names the engine.
func TestReview_StepShowsTheWholeFileByDifftastic(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("difft"); err != nil {
		t.Skip("needs difftastic's difft on PATH")
	}
	repo := shopRepo(t)
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "shop.go · difftastic")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "   4    4    func Checkout(items []int) int {", "code outside the step stays on screen, numbered on both sides")
	assert.Contains(t, view, "  14      -", "a deleted line has its old number only")
	assert.Contains(t, view, "        14 +", "an added line has its new number only")
	assert.Contains(t, view, "  11   11        for _, i := range items {")
}

// o folds away what is outside the step's function, and o again shows it.
func TestReview_OFoldsOutsideTheStep(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("difft"); err != nil {
		t.Skip("needs difftastic's difft on PATH")
	}
	repo := shopRepo(t)
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "shop.go · difftastic")
	tm.Send(runes("o"))
	waitForText(t, tm, "lines outside this step")
	view := ansi.Strip(quit(t, tm))

	assert.NotContains(t, view, "func Checkout(items []int) int {", "Checkout is outside the step, folded")
	assert.Contains(t, view, "return sum + sum/10")
}

// side by side follows review.layout and fills a side with no line in the
// row with ╱.
func TestReview_SideBySideFromTheConfig(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("difft"); err != nil {
		t.Skip("needs difftastic's difft on PATH")
	}
	repo := shopRepo(t)
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Config: config.Config{Review: config.Review{Layout: config.LayoutSideBySide}},
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "│  14 +")
	quit(t, tm)
}

// A step in a file already loaded opens on its own function, not at the
// top of the file: ]s from Checkout to Total in the same file scrolls Total's
// change into view, and [s brings Checkout's back.
func TestReview_StepInALoadedFileOpensOnItsChange(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("difft"); err != nil {
		t.Skip("needs difftastic's difft on PATH")
	}
	repo := longFileRepo(t)
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "return Total(items) + 1")
	tm.Send(runes("]"))
	tm.Send(runes("s"))
	waitForText(t, tm, "return sum + sum/10")
	tm.Send(runes("["))
	tm.Send(runes("s"))
	waitForText(t, tm, "return Total(items) + 1")
	quit(t, tm)
}

// A context step in a file outside the diff shows that file at the head,
// unchanged: Checkout, in checkout.go, calls the changed Total.
func TestReview_ContextStepInAnUnchangedFile(t *testing.T) {
	t.Parallel()
	repo := splitShopRepo(t)
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "return sum + sum/10")
	tm.Send(runes("["))
	tm.Send(runes("["))
	waitForText(t, tm, "return Total(items)")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "not changed")
	assert.NotContains(t, view, "isn't loaded")
	assert.Contains(t, view, "func Checkout(items []int) int {")
}

func TestReview_SendPane(t *testing.T) {
	t.Parallel()
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: shopRepo(t), Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")

	tm.Send(runes("S"))
	waitForText(t, tm, "┏━ comments  0 of 0 comments · comment")
	tm.Send(runes("v"))
	waitForText(t, tm, "┏━ comments  0 of 0 comments · approve")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "no comments waiting to be sent")
	assert.Contains(t, view, "v verdict · b comment", "with no drafts the edge still has v and b")
	assert.NotContains(t, view, "b to write one", "the keys are in the bottom edge, not the body")
}

func TestReview_SendPaneEnterOpensTheLineAndEscComesBack(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	key := store.LocalKey(repo, "main", "feature")
	require.NoError(t, db.SaveReviewState(context.Background(), key, store.ReviewState{Comments: []store.Comment{
		{ID: "a", Kind: store.KindNit, Path: "shop.go", Side: store.SideHead, Line: 9, Body: "rename"},
		{ID: "b", Kind: store.KindQuestion, Path: "shop.go", Side: store.SideHead, Line: 14, Body: "round down?"},
	}}))
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("S"))
	waitForText(t, tm, "2 of 2 comments")

	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	waitForText(t, tm, "┏━ comments")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "▸ ☑ question", "the same comment is selected")
}

// twoCommitRepo is shopRepo with a second commit on the feature branch.
func twoCommitRepo(t *testing.T) string {
	t.Helper()
	dir := shopRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.md"), []byte("tax\n"), 0o600))
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "notes"}} {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
	}
	return dir
}

func TestReview_CommitsPane(t *testing.T) {
	t.Parallel()
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: twoCommitRepo(t), Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")

	tm.Send(runes("C"))
	waitForText(t, tm, "┏━ commits  2 · oldest first")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "⏎ review it · V range · a all · esc rail")
	assert.NotContains(t, view, "V then ⏎", "the keys are in the bottom edge, not the body")
}

func TestReview_CommitsPaneReviewsARange(t *testing.T) {
	t.Parallel()
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: twoCommitRepo(t), Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("C"))
	waitForText(t, tm, "2 · oldest first")

	tm.Send(runes("V"))
	tm.Send(runes("j"))
	waitForText(t, tm, "2 · marking 2")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return regexp.MustCompile(` · [0-9a-f]{7}\.\.[0-9a-f]{7} `).Match([]byte(ansi.Strip(string(out))))
	}, teatest.WithDuration(waitFor))
	quit(t, tm)
}

func TestReview_CommitsPaneHGoesToTheRail(t *testing.T) {
	t.Parallel()
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: twoCommitRepo(t), Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("C"))
	waitForText(t, tm, "┏━ commits")

	tm.Send(runes("h"))
	waitForText(t, tm, "╭─ commits")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, " review  ⏎ open")
}

func TestReview_CommitsPaneEscStopsMarkingThenLeaves(t *testing.T) {
	t.Parallel()
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: twoCommitRepo(t), Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("C"))
	tm.Send(runes("V"))
	waitForText(t, tm, "2 · marking 1")

	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	waitForText(t, tm, "2 · oldest first")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	waitForText(t, tm, "╭─ commits")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, " review  ⏎ open", "the second esc gives the rail the focus")
}

// splitShopRepo is shopRepo with Checkout in its own file, which the feature
// branch doesn't touch.
func splitShopRepo(t *testing.T) string {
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
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	}
	git("init", "-q", "-b", "main")
	write("go.mod", "module example.com/shop\n\ngo 1.22\n")
	write("checkout.go", `package shop

// Checkout charges for the items.
func Checkout(items []int) int {
	return Total(items)
}
`)
	write("total.go", `package shop

// Total adds the items up.
func Total(items []int) int {
	sum := 0
	for _, i := range items {
		sum += i
	}
	return sum
}
`)
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "feature")
	write("total.go", `package shop

// Total adds the items up, with tax.
func Total(items []int) int {
	sum := 0
	for _, i := range items {
		sum += i
	}
	return sum + sum/10
}
`)
	git("commit", "-q", "-am", "feature")
	return dir
}

// longFileRepo has Checkout and Total in one file, apart by more than a
// screen, both changed: Checkout calls Total.
func longFileRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
	}
	var filler strings.Builder
	for i := range 60 {
		fmt.Fprintf(&filler, "\n// Pad%d is padding.\nfunc Pad%d() {}\n", i, i)
	}
	src := func(checkout, total string) string {
		return "package shop\n\n// Checkout charges.\nfunc Checkout(items []int) int {\n\treturn " + checkout + "\n}\n" + filler.String() +
			"\n// Total adds.\nfunc Total(items []int) int {\n\tsum := 0\n\tfor _, i := range items {\n\t\tsum += i\n\t}\n\treturn " + total + "\n}\n"
	}
	git("init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/shop\n\ngo 1.22\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shop.go"), []byte(src("Total(items)", "sum")), 0o600))
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "feature")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shop.go"), []byte(src("Total(items) + 1", "sum + sum/10")), 0o600))
	git("commit", "-q", "-am", "feature")
	return dir
}

// A kept finding shows the kind its comment was saved as, not the agent's.
func TestReview_KeptFindingShowsCommentKind(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	agent := func(context.Context, config.AI, string) (string, error) {
		return `{"overview": "Total adds tax.", "findings": [{"severity": "question", "path": "shop.go", "line": 14, "text": "Should tax round down?"}]}`, nil
	}
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Agent: agent,
		Config: config.Config{AI: config.AI{Agent: config.AgentClaude}},
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("a"))
	waitForText(t, tm, "Should tax round down?")
	tm.Send(runes("A"))
	waitForText(t, tm, "── ◆ OPEN")
	tm.Send(runes("y"))
	waitForText(t, tm, "question comment · shop.go:14")
	tm.Send(tea.KeyMsg{Type: tea.KeyTab})
	waitForText(t, tm, "nit comment · shop.go:14")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "nit ✓ kept · shop.go:14")
	quit(t, tm)
}

// The finding preview keeps its keys in the bottom edge, never in its title.
func TestReview_FindingPreviewTitleHasNoKeys(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	agent := func(context.Context, config.AI, string) (string, error) {
		return `{"overview": "Total adds tax.", "findings": [{"severity": "question", "path": "shop.go", "line": 14, "text": "Should tax round down?"}]}`, nil
	}
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Agent: agent,
		Config: config.Config{AI: config.AI{Agent: config.AgentClaude}},
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("a"))
	waitForText(t, tm, "Should tax round down?")
	tm.Send(runes("A"))
	waitForText(t, tm, "y draft · n dismiss · ⏎ open line")
	view := ansi.Strip(quit(t, tm))

	assert.NotContains(t, view, "y draft comment")
	assert.Contains(t, view, "┏━ ai  1 open (?1)", "the title names the pane, never its keys")
}

// An AI finding shows in a box under its line in the path view; tab focuses
// it, and y there makes it a draft comment.
func TestReview_FindingUnderItsLine(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	agent := func(context.Context, config.AI, string) (string, error) {
		return `{"overview": "Total adds tax.", "findings": [{"severity": "question", "path": "shop.go", "line": 14, "text": "Should tax round down?"}]}`, nil
	}
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, Agent: agent,
		Config: config.Config{AI: config.AI{Agent: config.AgentClaude}},
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("a"))
	waitForText(t, tm, "1 open finding (?1)")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "◆ ai · line 14")
	keys(tm, "]", "c")
	tm.Send(runes("j"))
	tm.Send(tea.KeyMsg{Type: tea.KeyTab})
	waitForAll(t, tm, "this line  y make it my comment", "› change 1/2 › this line")
	tm.Send(runes("y"))
	waitForText(t, tm, "ctrl+s save")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "● your question · line 14")
	quit(t, tm)

	st, err := db.ReviewState(context.Background(), store.LocalKey(repo, "main", "feature"))
	require.NoError(t, err)
	require.Len(t, st.Comments, 1)
	assert.Equal(t, "Should tax round down?", st.Comments[0].Body)
	assert.Equal(t, 14, st.Comments[0].Line)
}

// AI findings and draft comments also appear under their line in side-by-side
// view, and tab focuses "this line" so y makes a finding a draft comment.
func TestReview_FindingUnderItsLineSideBySide(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	agent := func(context.Context, config.AI, string) (string, error) {
		return `{"overview": "Total adds tax.", "findings": [{"severity": "question", "path": "shop.go", "line": 14, "text": "Should tax round down?"}]}`, nil
	}
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, Agent: agent,
		Config: config.Config{
			AI:     config.AI{Agent: config.AgentClaude},
			Review: config.Review{Layout: config.LayoutSideBySide},
		},
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("a"))
	waitForText(t, tm, "Should tax round down?")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "◆ ai · line 14")
	keys(tm, "]", "c")
	tm.Send(tea.KeyMsg{Type: tea.KeyTab})
	waitForText(t, tm, "this line  y make it my comment")
	tm.Send(runes("y"))
	waitForText(t, tm, "ctrl+s save")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "● your question · line 14")
	quit(t, tm)

	st, err := db.ReviewState(context.Background(), store.LocalKey(repo, "main", "feature"))
	require.NoError(t, err)
	require.Len(t, st.Comments, 1)
	assert.Equal(t, "Should tax round down?", st.Comments[0].Body)
	assert.Equal(t, 14, st.Comments[0].Line)
}

// Moving onto a path in the rail previews its diff without marking hunks seen;
// Enter focuses the diff and marks the hunk seen, and \ toggles hiding the rail.
func TestReview_PreviewDoesNotMarkSeenAndBackslashHidesRail(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	key := store.LocalKey(repo, "main", "feature")
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")

	for range 5 {
		tm.Send(runes("j"))
	}
	waitForText(t, tm, "sum + sum/10")
	st, err := db.ReviewState(context.Background(), key)
	require.NoError(t, err)
	assert.Empty(t, st.Seen, "previewing from the rail never marks hunks seen")

	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "· 1/2 seen")
	assert.Eventually(t, func() bool {
		st, err := db.ReviewState(context.Background(), key)
		return err == nil && len(st.Seen) > 0
	}, waitFor, 20*time.Millisecond, "entering the diff marks visible hunks seen")
	tm.Send(runes("\\"))
	view := ansi.Strip(quit(t, tm))

	assert.NotContains(t, view, "paths (1)", "\\ hides the review rail")
}

// The overview and the rail always say which commits the review covers, and
// gs switches between all of them and only those since the last review.
func TestReview_ScopeIsAlwaysShown(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		reviewed bool
		keys     []string
		want     []string
		absent   []string
	}{
		{name: "never reviewed", want: []string{"scope  all 2 commits"}, absent: []string{"gs →"}},
		{name: "reviewed before, all", reviewed: true, want: []string{"scope  all 2 commits", "gs → 1 since", "review  all 2 · 0/"}},
		{name: "reviewed before, gs", reviewed: true, keys: []string{"g", "s"}, want: []string{"scope  Δ 1 commit since", "gs → all 2 commits", "review  Δ 1 · 0/"}},
		{name: "R goes back to all", reviewed: true, keys: []string{"g", "s", "R", "esc"}, want: []string{"review  all 2 · 0/"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := twoCommitRepo(t)
			db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, db.Close()) })
			if tt.reviewed {
				out, err := exec.Command("git", "-C", repo, "rev-parse", "feature^").CombinedOutput()
				require.NoError(t, err, "%s", out)
				require.NoError(t, db.SaveReviewState(context.Background(), store.LocalKey(repo, "main", "feature"), store.ReviewState{ReviewedHead: strings.TrimSpace(string(out))}))
			}
			tm := run(t, tui.Options{
				Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
				Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
			})
			waitForText(t, tm, "1 path through the change")
			for _, k := range tt.keys {
				if k == "esc" {
					tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
					continue
				}
				tm.Send(runes(k))
			}
			if len(tt.keys) > 0 {
				waitForText(t, tm, tt.want[len(tt.want)-1])
			}
			view := ansi.Strip(quit(t, tm))
			for _, w := range tt.want {
				assert.Contains(t, view, w)
			}
			for _, w := range tt.absent {
				assert.NotContains(t, view, w)
			}
		})
	}
}

// The rail's ai row counts the open findings and opens the ai pane: the
// findings grouped open and triaged over the one under the cursor; y and n
// triage it there, and only a blocking finding also waits under needs you.
func TestReview_AIPane(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	agent := func(context.Context, config.AI, string) (string, error) {
		return `{"overview": "Total adds tax.", "findings": [` +
			`{"severity": "blocking", "path": "shop.go", "line": 14, "text": "Overflows for big sums."},` +
			`{"severity": "question", "path": "shop.go", "line": 14, "text": "Should tax round down?"}]}`, nil
	}
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Agent: agent,
		Config: config.Config{AI: config.AI{Agent: config.AgentClaude}},
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("a"))
	waitForAll(t, tm, "2 open (!1 ?1) ┃", "needs you (1)")

	tm.Send(runes("A"))
	waitForAll(t, tm, "┏━ ai", "── ◆ OPEN", "return sum + sum/10")
	tm.Send(runes("j"))
	tm.Send(runes("n"))
	waitForText(t, tm, "── ✗ DISMISSED")
	tm.Send(runes("{"))
	waitForText(t, tm, "▸ ! Overflows for big sums.")
	tm.Send(runes("}"))
	waitForText(t, tm, "▸ ? Should tax round down?")
	tm.Send(runes("u"))
	waitForText(t, tm, "undid triage")
	tm.Send(runes("h"))
	waitForText(t, tm, "review  ⏎ open")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "! Overflows for big sums.", "a blocking finding waits under needs you")
	assert.NotContains(t, view, "? Should tax round down?  shop.go", "a question doesn't")
}

// The commits pane, oldest first, sets the commits you reviewed apart from
// those after your last review, and } and { jump between them.
func TestReview_CommitsPaneGroups(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		reviewed bool
		want     []string
		absent   []string
	}{
		{name: "never reviewed", want: []string{"── ≡ COMMITS"}, absent: []string{"SINCE YOUR REVIEW"}},
		{name: "reviewed before", reviewed: true, want: []string{"── ✓ REVIEWED BEFORE", "── Δ SINCE YOUR REVIEW"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := twoCommitRepo(t)
			db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, db.Close()) })
			if tt.reviewed {
				out, err := exec.Command("git", "-C", repo, "rev-parse", "feature^").CombinedOutput()
				require.NoError(t, err, "%s", out)
				require.NoError(t, db.SaveReviewState(context.Background(), store.LocalKey(repo, "main", "feature"), store.ReviewState{ReviewedHead: strings.TrimSpace(string(out))}))
			}
			tm := run(t, tui.Options{
				Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
				Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
			})
			waitForText(t, tm, "1 path through the change")
			tm.Send(runes("C"))
			waitForText(t, tm, tt.want[0])
			if tt.reviewed {
				tm.Send(runes("}"))
				waitForText(t, tm, "▸ ")
			}
			view := ansi.Strip(quit(t, tm))
			last := -1
			for _, w := range tt.want {
				at := strings.Index(view, w)
				assert.Greater(t, at, last, w)
				last = at
			}
			for _, w := range tt.absent {
				assert.NotContains(t, view, w)
			}
			if tt.reviewed {
				lines := strings.Split(view, "\n")
				for _, l := range lines {
					if strings.Contains(l, "▸ ") && strings.Contains(l, "┃ ▸") {
						assert.Contains(t, l, "notes", "} lands on the first commit since the review")
					}
				}
			}
		})
	}
}

// The comments pane keeps what goes out, blocking first, apart from what is
// left out, and the review is sent from its end.
func TestReview_SendPaneSections(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.SaveReviewState(context.Background(), store.LocalKey(repo, "main", "feature"), store.ReviewState{Comments: []store.Comment{
		{ID: "a", Kind: store.KindNit, Path: "shop.go", Side: store.SideHead, Line: 9, Body: "rename"},
		{ID: "b", Kind: store.KindQuestion, Path: "shop.go", Side: store.SideHead, Line: 14, Body: "round down?"},
		{ID: "c", Kind: store.KindBlocking, Path: "shop.go", Side: store.SideHead, Line: 14, Body: "overflow"},
	}}))
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("S"))
	waitForText(t, tm, "▸ ☑ blocking")
	tm.Send(runes(" "))
	waitForText(t, tm, "▸ ☐ blocking")
	tm.Send(runes("{"))
	waitForText(t, tm, "▸ ☑ question")
	tm.Send(runes("}"))
	waitForText(t, tm, "▸ ☐ blocking")
	view := ansi.Strip(quit(t, tm))

	order := []string{"── ☑ TO SEND", "☑ question", "☑ nit", "── ☐ LEFT OUT, ONLY FOR YOU", "☐ blocking", "── ↑ SEND 2 COMMENTS AS ONE REVIEW", "request-changes"}
	last := -1
	for _, w := range order {
		at := strings.Index(view, w)
		assert.Greater(t, at, last, w)
		last = at
	}
}

// twoPathRepo changes Total and Refund, which nothing shares, so gopls finds
// two paths: Checkout to Total, and Return to Refund.
func twoPathRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
	}
	write := func(text string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shop.go"), []byte(text), 0o600))
	}
	const shop = `package shop

// Checkout charges for the items.
func Checkout(items []int) int {
	return Total(items)
}

// Total adds the items up.
func Total(items []int) int {
	return %s
}

// Return gives the money back. The comment runs long so that Total's
// change and Refund's sit in hunks of their own:
//
%s
func Return(sum int) int {
	return Refund(sum)
}

// Refund is what goes back.
func Refund(sum int) int {
	return %s
}
`
	git("init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/shop\n\ngo 1.22\n"), 0o600))
	filler := strings.Repeat("//\n", 60)
	write(fmt.Sprintf(shop, "len(items)", filler, "sum"))
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "feature")
	write(fmt.Sprintf(shop, "len(items) * 2", filler, "sum - 1"))
	git("commit", "-q", "-am", "feature")
	return dir
}

// A hunk that runs past the end of the function its step shows still counts
// as seen once its lines in that function have been on screen.
func TestReview_HunkPastTheFunctionIsSeen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	write := func(text string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shop.go"), []byte(text), 0o600))
	}
	const shop = `package shop

// Checkout charges for the items.
func Checkout(items []int) int {
	return Total(items)
}

// Total adds the items up.
func Total(items []int) int {
	return len(items)
%s`
	git("init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/shop\n\ngo 1.22\n"), 0o600))
	write(fmt.Sprintf(shop, "}\n"))
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "feature")
	write(fmt.Sprintf(shop, "} // counted\n\n// Totals are counts for now.\n"))
	git("commit", "-q", "-am", "feature")

	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: dir, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")

	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "} // counted")
	quit(t, tm)

	st, err := db.ReviewState(context.Background(), store.LocalKey(dir, "main", "feature"))
	require.NoError(t, err)
	assert.Len(t, st.Seen, 1, "the hunk's lines in Total were on screen")
}

// A hunk that only reformats has nothing to read: difftastic sees no change
// in it, so it counts as seen once its step is on screen.
func TestReview_FormattingOnlyHunkIsSeen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	write := func(text string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shop.go"), []byte(text), 0o600))
	}
	const shop = `package shop

type Order struct {
	ID    int
	Total int
}

// Checkout charges for the items.
func Checkout(items []int) Order {
%s	return Order{
%s	}
}
`
	filler := strings.Repeat("\t_ = len(items)\n", 80)
	git("init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/shop\n\ngo 1.22\n"), 0o600))
	write(fmt.Sprintf(shop, filler, "\t\tID:    1,\n\t\tTotal: len(items),\n"))
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "feature")
	write(fmt.Sprintf(shop, filler, "\t\tID:     1,\n\t\tTotal:  len(items),\n"))
	git("commit", "-q", "-am", "feature")

	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: dir, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")

	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "func Checkout")
	quit(t, tm)

	st, err := db.ReviewState(context.Background(), store.LocalKey(dir, "main", "feature"))
	require.NoError(t, err)
	assert.Len(t, st.Seen, 1, "the reformatted hunk was on screen")
}

// Once every change on a path is seen, the app says so and stays: ]u goes to
// what is left, and after the last one the review is through.
func TestReview_PathDoneSaysSo(t *testing.T) {
	t.Parallel()
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: twoPathRepo(t), Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "2 paths through the change")

	tm.Send(runes("1"))
	waitForText(t, tm, "✓ path 1 reviewed: Total · 1 change · ]u for what is left")
	keys(tm, "]", "u")
	waitForText(t, tm, "all paths reviewed · S to send")
	quit(t, tm)
}

// d, D and V then d remove drafts from the send pane once y confirms; any
// other key keeps them, and u brings back what the last removal took.
func TestReview_SendPaneRemoves(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		keys []string
		ask  string
		left []string
		gone []string
	}{
		{name: "d asks, y removes the one", keys: []string{"d"}, ask: "remove 1 comment? y", left: []string{"round down?", "rename"}, gone: []string{"overflow"}},
		{name: "d then n keeps it", keys: []string{"d", "n"}, left: []string{"overflow", "round down?", "rename"}},
		{name: "d then esc keeps it", keys: []string{"d", "esc"}, left: []string{"overflow", "round down?", "rename"}},
		{name: "D removes the left-out ones", keys: []string{" ", "g", "g", " ", "D"}, ask: "remove 2 left-out comments? y", left: []string{"rename"}, gone: []string{"overflow", "round down?"}},
		{name: "V marks a run, d removes it", keys: []string{"V", "j", "d"}, ask: "remove 2 comments? y", left: []string{"rename"}, gone: []string{"overflow", "round down?"}},
		{name: "u brings them back", keys: []string{"V", "j", "d", "y", "u"}, left: []string{"overflow", "round down?", "rename"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := shopRepo(t)
			db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, db.Close()) })
			require.NoError(t, db.SaveReviewState(context.Background(), store.LocalKey(repo, "main", "feature"), store.ReviewState{Comments: []store.Comment{
				{ID: "a", Kind: store.KindNit, Path: "shop.go", Side: store.SideHead, Line: 9, Body: "rename"},
				{ID: "b", Kind: store.KindQuestion, Path: "shop.go", Side: store.SideHead, Line: 14, Body: "round down?"},
				{ID: "c", Kind: store.KindBlocking, Path: "shop.go", Side: store.SideHead, Line: 14, Body: "overflow"},
			}}))
			tm := run(t, tui.Options{
				Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
				Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
			})
			waitForText(t, tm, "1 path through the change")
			tm.Send(runes("S"))
			waitForText(t, tm, "── ☑ TO SEND")
			for _, k := range tt.keys {
				if k == "esc" {
					tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
					continue
				}
				tm.Send(runes(k))
			}
			if tt.ask != "" {
				waitForText(t, tm, tt.ask)
				tm.Send(runes("y"))
				waitForText(t, tm, fmt.Sprintf("of %s", count(len(tt.left), "comment")))
			}
			view := ansi.Strip(quit(t, tm))
			assert.Contains(t, view, "┏━ comments", "the pane stays open")
			assert.NotContains(t, view, "y removes", "the question is gone")
			for _, w := range tt.left {
				assert.Contains(t, view, w)
			}
			for _, w := range tt.gone {
				assert.NotContains(t, view, "  "+w)
			}
		})
	}
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
