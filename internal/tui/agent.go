package tui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// AgentAsk is what the agent of the session beside the app asks of the review
// on screen: to read it, to read one file's diff, or to suggest comments
// (ADR 0043). One of Read, Diff and Suggest is set.
type AgentAsk struct {
	ID   string `json:"id"`
	Read bool   `json:"read"`
	// Diff is the path of a file.
	Diff    string       `json:"diff"`
	Suggest *Suggestions `json:"suggest"`
	// OthersCanRead says the session isn't private.
	OthersCanRead bool `json:"othersCanRead"`
	// Answer gets the answer, once.
	Answer func(AgentAnswer) `json:"-"`
}

// Suggestions are comments for the reviewer to keep, edit or discard.
type Suggestions struct {
	// Review is what reading the review called it, so a suggestion never lands
	// on another one that the reviewer opened since.
	Review   string       `json:"review"`
	Overview string       `json:"overview"`
	Comments []Suggestion `json:"comments"`
}

// Suggestion is one comment on Line of the file's new version, on the lines
// up to EndLine, or on a thread.
type Suggestion struct {
	Path     string `json:"path"`
	Line     int    `json:"line"`
	EndLine  int    `json:"endLine"`
	Thread   string `json:"thread"`
	Severity string `json:"severity"`
	Text     string `json:"text"`
	Checked  string `json:"checked"`
}

// AgentAnswer answers an AgentAsk with text for the agent to read.
type AgentAnswer struct {
	ID    string `json:"id"`
	Text  string `json:"text,omitempty"`
	Error string `json:"error,omitempty"`
}

type suggestedMsg struct {
	review   protocol.ReviewID
	overview string
	findings []store.Finding
	answer   func(AgentAnswer)
	refused  []string
}

func (a *App) agentAsks(ask AgentAsk) tea.Cmd {
	answer := func(text string, err error) {
		out := AgentAnswer{ID: ask.ID, Text: text}
		if err != nil {
			out.Error = err.Error()
		}
		ask.Answer(out)
	}
	r := a.review
	if why := r.agentBlocked(a, ask); why != "" {
		return a.do(func(context.Context) tea.Msg {
			answer("", errors.New(why))
			return nil
		})
	}
	id := r.opened.Review
	switch {
	case ask.Suggest != nil:
		s := *ask.Suggest
		threads := r.allThreads()
		files := make([]string, 0, len(r.opened.Files))
		for _, f := range r.opened.Files {
			files = append(files, f.Path)
		}
		return a.do(func(ctx context.Context) tea.Msg {
			msg := suggestedMsg{review: id, overview: strings.TrimSpace(s.Overview), answer: func(out AgentAnswer) {
				out.ID = ask.ID
				ask.Answer(out)
			}}
			texts := map[string][]string{}
			for i, c := range s.Comments {
				f, err := a.findingOf(ctx, id, c, files, threads, texts)
				if err != nil {
					msg.refused = append(msg.refused, fmt.Sprintf("Comment %d: %v.", i+1, err))
					continue
				}
				msg.findings = append(msg.findings, f)
			}
			return msg
		})
	case ask.Diff != "":
		return a.do(func(ctx context.Context) tea.Msg {
			doc, err := a.fetchDiff(ctx, id, ask.Diff)
			if err != nil {
				answer("", err)
				return nil
			}
			answer(unified(doc.lines), nil)
			return nil
		})
	}
	text := r.forAgent(a)
	return a.do(func(context.Context) tea.Msg {
		answer(text, nil)
		return nil
	})
}

// agentBlocked says why the agent gets nothing of the open review, or "".
// Suggestions carry only what the agent wrote, so who can read the session
// doesn't matter to them.
func (r *review) agentBlocked(a *App, ask AgentAsk) string {
	switch {
	case r == nil || r.opened == nil:
		return "no review is open in Trail: ask the reviewer to open one beside this chat"
	case r.target.Pull != nil && r.discussBlocked(a) != "":
		return r.discussBlocked(a)
	case ask.Suggest != nil && ask.Suggest.Review != r.agentName():
		return fmt.Sprintf("Trail shows %q now, not %q: read the review again, or ask the reviewer to go back to the other one", r.agentName(), ask.Suggest.Review)
	case ask.Suggest == nil && ask.OthersCanRead && r.target.scope == scopeNone && !a.othersMayRead:
		return "other people can read this session, and the reviewer hasn't agreed to that: they agree by pressing i in Trail and sending something"
	}
	return ""
}

func (r *review) agentName() string {
	if p := r.target.Pull; p != nil {
		return fmt.Sprintf("%s#%d", p.Repo, p.Number)
	}
	return r.title()
}

// forAgent is the review as text: what it changes, its paths and threads, and
// where the reviewer is.
func (r *review) forAgent(a *App) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Review name: %s\nCommits: %s..%s\n", r.agentName(), short(r.opened.Commits.Base), short(r.opened.Commits.Head))
	b.WriteString(r.material(a))
	b.WriteString("\nFiles:\n")
	for _, f := range r.opened.Files {
		fmt.Fprintf(&b, "- %s\n", f.Path)
	}
	for _, t := range r.allThreads() {
		if t.Resolved || len(t.Comments) == 0 {
			continue
		}
		about := threadAskContext(t)
		fmt.Fprintf(&b, "\nOpen %s (id %s):\n%s\n", about.label, t.ID, about.extra)
	}
	if fs := r.openFindings(); len(fs) > 0 {
		b.WriteString("\nSuggestions the reviewer hasn't answered yet:\n")
		for _, f := range fs {
			fmt.Fprintf(&b, "- %s: %s\n", findingWhere(f), f.Text)
		}
	}
	if at := r.currentAskContext(a); at.label != wholeChange {
		fmt.Fprintf(&b, "\nThe reviewer is looking at %s:\n%s\n", at.label, at.extra)
	}
	return b.String()
}

func (a *App) fetchDiff(ctx context.Context, review protocol.ReviewID, path string) (*diffDoc, error) {
	var result protocol.FileDiffResult
	if err := a.request(ctx, protocol.MethodReviewFileDiff, map[string]any{"review": review, "path": path}, &result); err != nil {
		return nil, fmt.Errorf("reading the diff of %s: %w", path, err)
	}
	return newDiffDoc(path, result), nil
}

// findingOf checks that c points at something in the review. texts keeps the
// new version of each file read so far.
func (a *App) findingOf(
	ctx context.Context, review protocol.ReviewID, c Suggestion, files []string, threads []forge.Thread, texts map[string][]string,
) (store.Finding, error) {
	f := store.Finding{
		Path: c.Path, Line: c.Line, Thread: c.Thread, Severity: findingKind(c.Severity),
		Text: strings.TrimSpace(c.Text), Checked: strings.TrimSpace(c.Checked), Suggested: true,
	}
	if f.Text == "" {
		return store.Finding{}, errors.New("it has no text")
	}
	if c.Thread != "" {
		i := slices.IndexFunc(threads, func(t forge.Thread) bool { return t.ID == c.Thread && len(t.Comments) > 0 })
		if i < 0 {
			return store.Finding{}, fmt.Errorf("the review has no thread %q", c.Thread)
		}
		f.Path, f.Line, f.Severity = threads[i].Path, threads[i].Line, store.KindNote
		f.ID = findingID(c.Thread, f)
		return f, nil
	}
	if !slices.Contains(files, c.Path) {
		return store.Finding{}, fmt.Errorf("%q isn't a file of the change", c.Path)
	}
	text, read := texts[c.Path]
	if !read {
		doc, err := a.fetchDiff(ctx, review, c.Path)
		if err != nil {
			return store.Finding{}, err
		}
		text = doc.newText
		texts[c.Path] = text
	}
	last := max(c.Line, c.EndLine)
	if c.Line < 1 || last > len(text) {
		return store.Finding{}, fmt.Errorf("%s has lines 1 to %d after the change, not %s", c.Path, len(text), lineRange(c.Line, last))
	}
	if last > c.Line {
		f.EndLine = last
	}
	f.Anchor = strings.TrimSpace(text[last-1])
	f.ID = findingID(c.Path, f)
	return f, nil
}

func lineRange(from, to int) string {
	if to > from {
		return fmt.Sprintf("%d to %d", from, to)
	}
	return strconv.Itoa(from)
}

// findingID is the same for the same suggestion, so an agent that repeats one
// doesn't bring back what the reviewer discarded.
func findingID(on string, f store.Finding) string {
	sum := sha256.Sum256([]byte(on + "\x00" + f.Anchor + "\x00" + f.Text))
	return hex.EncodeToString(sum[:8])
}

func findingKind(severity string) store.CommentKind {
	switch kind := store.CommentKind(severity); kind {
	case store.KindBlocking, store.KindQuestion, store.KindNit, store.KindNote:
		return kind
	}
	return store.KindQuestion
}

// suggested adds the agent's suggestions to the review's findings.
func (a *App) suggested(msg suggestedMsg) tea.Cmd {
	r := a.review
	if r == nil || r.opened == nil || r.opened.Review != msg.review {
		return a.do(func(context.Context) tea.Msg {
			msg.answer(AgentAnswer{Error: "the review changed meanwhile: read it again"})
			return nil
		})
	}
	ai := store.AIAnswer{}
	if r.state.AI != nil {
		ai = *r.state.AI
		ai.Findings = slices.Clone(ai.Findings)
	}
	ai.Head = r.opened.Commits.Head
	if msg.overview != "" {
		ai.Overview = msg.overview
	}
	added := 0
	for _, f := range msg.findings {
		if !slices.ContainsFunc(ai.Findings, func(had store.Finding) bool { return had.ID == f.ID }) {
			ai.Findings = append(ai.Findings, f)
			added++
		}
	}
	r.state.AI = &ai
	text := count(len(msg.findings), "comment") + " shown to the reviewer as a suggestion. They keep, edit or discard each one; nothing is sent to GitHub."
	if len(msg.refused) > 0 {
		text += "\nNot shown:\n" + strings.Join(msg.refused, "\n")
	}
	if added > 0 {
		a.done(count(added, "suggestion") + " from the agent")
	}
	cmds := []tea.Cmd{a.save(), a.do(func(context.Context) tea.Msg {
		msg.answer(AgentAnswer{Text: text})
		return nil
	})}
	for _, f := range msg.findings {
		if f.Path != "" {
			cmds = append(cmds, a.loadDiff(f.Path))
		}
	}
	return tea.Batch(cmds...)
}

// PageFinding is what the page did with a suggestion shown in the chat.
type PageFinding struct {
	ID string `json:"id"`
	// Do is "keep", "edit" or "discard".
	Do string `json:"do"`
}

func (a *App) pageFinding(msg PageFinding) tea.Cmd {
	r := a.review
	if r == nil {
		return nil
	}
	f, ok := r.findingByID(msg.ID)
	if _, done := r.state.Findings[msg.ID]; !ok || done {
		return nil
	}
	switch msg.Do {
	case "keep":
		return r.keep(a, f)
	case "edit":
		a.screen = screenReview
		return r.keepEditing(a, f)
	case "discard":
		return r.dismiss(a, f)
	}
	return nil
}

// keepAsIs makes f a draft comment of the reviewer's in the agent's words.
func (r *review) keepAsIs(a *App, f store.Finding) tea.Cmd {
	c := r.commentOf(f)
	c.Body, c.Created = f.Text, time.Now()
	r.draft(c, -1)
	r.markFinding(f, store.FindingKept)
	a.done("kept as a draft: S sends it with your review")
	return a.save()
}

// PageSuggestion is a suggestion as the chat's card shows it.
type PageSuggestion struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Text string `json:"text"`
	// State is "open", "kept" or "discarded".
	State string `json:"state"`
}

func (a *App) pageSuggestions() []PageSuggestion {
	out := []PageSuggestion{}
	r := a.review
	if r == nil || r.state.AI == nil {
		return out
	}
	for _, f := range r.state.AI.Findings {
		if !f.Suggested {
			continue
		}
		state := "open"
		switch r.state.Findings[f.ID] {
		case store.FindingKept:
			state = "kept"
		case store.FindingDismissed:
			state = "discarded"
		}
		out = append(out, PageSuggestion{ID: f.ID, Path: f.Path, Text: f.Text, State: state})
	}
	return out
}
