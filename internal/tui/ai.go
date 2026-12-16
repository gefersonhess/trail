package tui

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

const (
	// promptFiles and promptBytes bound what one run sends: a pull request
	// past them is cut, and the prompt says so.
	promptFiles = 40
	promptBytes = 96 << 10
	markerTag   = "trail-review-json"
)

type aiState int

const (
	aiIdle aiState = iota
	aiReviewing
	aiAsking
)

var errNoJSON = errors.New("the agent's answer has no JSON object")

type aiMsg struct {
	answer store.AIAnswer
	err    error
}

type askedMsg struct {
	asked store.Asked
	err   error
}

// aiBlocked says why the agent can't run on this review, or "" when it can.
func (r *review) aiBlocked(a *App) string {
	cfg := a.opts.Config
	switch {
	case a.opts.Agent == nil || cfg.AI.Agent == config.AgentNone:
		return "no AI agent: choose one in settings"
	case r.target.Pull != nil:
		if h, ok := cfg.Host(r.target.Pull.Host); !ok || !h.AI {
			return r.target.Pull.Host + " doesn't allow its code to go to the AI: allow it in settings"
		}
	case r.opened == nil:
		return "the review isn't open yet"
	}
	return ""
}

// runAI asks the agent for an overview and findings, given the projections,
// the paths and the diffs (ADR 0020).
func (r *review) runAI(a *App) tea.Cmd {
	if why := r.aiBlocked(a); why != "" {
		a.notice = why
		return nil
	}
	if r.aiRun != aiIdle {
		return nil
	}
	r.aiRun = aiReviewing
	r.aiErr = ""
	aiCfg := a.opts.Config.AI
	head := r.opened.Commits.Head
	material := r.material(a)
	nonce := makeNonce()
	return a.do(func(ctx context.Context) tea.Msg {
		diffs, err := r.diffText(ctx, a)
		if err != nil {
			return aiMsg{err: err}
		}
		out, err := a.opts.Agent(ctx, aiCfg, reviewPrompt(aiCfg.Instructions, material, diffs, nonce))
		if err != nil {
			return aiMsg{err: fmt.Errorf("asking the agent: %w", err)}
		}
		answer, err := parseAnswer(out, head, nonce)
		answer.Model = aiCfg.Model
		answer.Thinking = string(aiCfg.Thinking)
		return aiMsg{answer: answer, err: err}
	})
}

func (r *review) ask(a *App, question string) tea.Cmd {
	if why := r.aiBlocked(a); why != "" {
		a.notice = why
		return nil
	}
	if r.aiRun != aiIdle {
		return nil
	}
	r.aiRun = aiAsking
	r.aiErr = ""
	aiCfg := a.opts.Config.AI
	material := r.material(a)
	var before []store.Asked
	if r.state.AI != nil {
		before = r.state.AI.Asked
	}
	return a.do(func(ctx context.Context) tea.Msg {
		diffs, err := r.diffText(ctx, a)
		if err != nil {
			return askedMsg{err: err}
		}
		out, err := a.opts.Agent(ctx, aiCfg, askPrompt(material, diffs, before, question))
		if err != nil {
			return askedMsg{err: fmt.Errorf("asking the agent: %w", err)}
		}
		return askedMsg{asked: store.Asked{Question: question, Answer: strings.TrimSpace(out)}}
	})
}

func (r *review) updateAI(a *App, msg tea.Msg) tea.Cmd {
	r.aiRun = aiIdle
	switch msg := msg.(type) {
	case aiMsg:
		if msg.err != nil {
			a.logErr("ai.review", msg.err)
			r.aiErr = errorText(msg.err)
			a.notice = r.aiErr
			return nil
		}
		r.aiErr = ""
		answer := msg.answer
		if r.state.AI != nil && r.state.AI.Head == answer.Head {
			answer.Asked = r.state.AI.Asked
		}
		r.state.AI = &answer
		r.finding = 0
		return a.save()
	case askedMsg:
		if msg.err != nil {
			a.logErr("ai.ask", msg.err)
			r.aiErr = errorText(msg.err)
			a.notice = r.aiErr
			return nil
		}
		r.aiErr = ""
		if r.state.AI == nil {
			r.state.AI = &store.AIAnswer{Head: r.opened.Commits.Head}
		}
		r.state.AI.Asked = append(r.state.AI.Asked, msg.asked)
		return a.save()
	}
	return nil
}

// material is what the prompt says about the review besides the diffs.
func (r *review) material(a *App) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Review: %s\n", r.title())
	if r.pull != nil && strings.TrimSpace(r.pull.Body) != "" {
		fmt.Fprintf(&b, "\nThe pull request's description:\n%s\n", strings.TrimSpace(r.pull.Body))
	}
	if r.projections != nil {
		data, err := json.Marshal(r.projections)
		if err == nil {
			fmt.Fprintf(&b, "\nWhat the change does to the public API and the dependencies:\n%s\n", data)
		}
	}
	if paths := r.pathList(); len(paths) > 0 {
		b.WriteString("\nPaths from entry points to the changed functions:\n")
		for _, p := range paths {
			var names []string
			for _, row := range p.Rows {
				n := r.nodes[row.Node]
				names = append(names, strings.Repeat("  ", row.Depth)+n.Short+" ("+string(n.Status)+")")
			}
			fmt.Fprintf(&b, "- %s\n%s\n", r.pathName(p), strings.Join(names, "\n"))
		}
	}
	return b.String()
}

// diffText asks for each changed file's diff and writes it as unified lines.
func (r *review) diffText(ctx context.Context, a *App) (string, error) {
	var b strings.Builder
	files := r.opened.Files
	cut := 0
	for i, f := range files {
		if i >= promptFiles || b.Len() > promptBytes {
			cut = len(files) - i
			break
		}
		var result protocol.FileDiffResult
		err := a.request(ctx, protocol.MethodReviewFileDiff, map[string]any{"review": r.opened.Review, "path": f.Path}, &result)
		if err != nil {
			return "", fmt.Errorf("reading a diff for the agent: %w", err)
		}
		fmt.Fprintf(&b, "\n--- %s\n", f.Path)
		for _, l := range newDiffDoc(f.Path, result).lines {
			switch l.kind {
			case lineAdd:
				fmt.Fprintf(&b, "+%5d %s\n", l.new, l.text)
			case lineDel:
				fmt.Fprintf(&b, "-%5d %s\n", l.old, l.text)
			case lineSame:
				fmt.Fprintf(&b, " %5d %s\n", l.new, l.text)
			case lineFold, lineUnset:
			}
		}
	}
	if cut > 0 {
		fmt.Fprintf(&b, "\n(%d more files are left out: the change is too big for one prompt.)\n", cut)
	}
	return b.String(), nil
}

// defaultInstructions open the review prompt unless config.toml's
// ai.instructions replace them.
const defaultInstructions = `You help a person review a change. They read every line themselves; you orient them and point at what deserves a closer look. Don't praise, don't summarise each file, and only report findings you can point at a line for.`

func makeNonce() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "tr" + hex.EncodeToString(b[:])
}

func markerOpen(nonce string) string  { return "<" + markerTag + ":" + nonce + ">" }
func markerClose(nonce string) string { return "</" + markerTag + ":" + nonce + ">" }

// answerFormat stays whatever the instructions say: parseAnswer reads it.
func answerFormat(nonce string) string {
	openTag, closeTag := markerOpen(nonce), markerClose(nonce)
	return fmt.Sprintf(
		"Answer with one JSON object and nothing else, wrapped in %s and %s:\n%s\n"+
			`{"overview": "two or three sentences on what the change does to the system", "findings": [{"severity": "blocking|question|nit", "path": "file path", "line": 0, "function": "name", "text": "one sentence"}]}`+
			"\n%s\n\nLine numbers are the new file's, as in the diff below. An empty findings list is a fine answer.",
		openTag, closeTag, openTag, closeTag,
	)
}

func reviewPrompt(instructions, material, diffs, nonce string) string {
	if strings.TrimSpace(instructions) == "" {
		instructions = defaultInstructions
	}
	return strings.TrimSpace(instructions) + "\n\n" + answerFormat(nonce) + "\n\n" + material +
		"\nThe diff, each line with its line number:\n" + diffs
}

func askPrompt(material, diffs string, before []store.Asked, question string) string {
	var b strings.Builder
	b.WriteString("You help a person review a change. Answer their question about it in a few sentences of plain text, naming files and lines where it helps.\n\n")
	b.WriteString(material)
	b.WriteString("\nThe diff:\n" + diffs)
	for _, q := range before {
		fmt.Fprintf(&b, "\nThey asked: %s\nYou answered: %s\n", q.Question, q.Answer)
	}
	fmt.Fprintf(&b, "\nTheir question: %s\n", question)
	return b.String()
}

// extractJSONPayload pulls the JSON object out of the agent's answer. When a
// per-run marker nonce is present in the output, the last complete marked
// block wins so braces in prose or diffs cannot break parsing.
func extractJSONPayload(out, nonce string) (string, bool) {
	if nonce != "" {
		openTag, closeTag := markerOpen(nonce), markerClose(nonce)
		if end := strings.LastIndex(out, closeTag); end >= 0 {
			if start := strings.LastIndex(out[:end], openTag); start >= 0 {
				block := out[start+len(openTag) : end]
				s, e := strings.Index(block, "{"), strings.LastIndex(block, "}")
				if s >= 0 && e >= s {
					return block[s : e+1], true
				}
			}
		}
	}
	start, end := strings.Index(out, "{"), strings.LastIndex(out, "}")
	if start < 0 || end < start {
		return "", false
	}
	return out[start : end+1], true
}

// parseAnswer reads the JSON object out of the agent's answer, which may
// come wrapped in marker tags, prose, or a code fence.
func parseAnswer(out, head, nonce string) (store.AIAnswer, error) {
	payload, ok := extractJSONPayload(out, nonce)
	if !ok {
		return store.AIAnswer{}, errNoJSON
	}
	var raw struct {
		Overview string `json:"overview"`
		Findings []struct {
			Severity string `json:"severity"`
			Path     string `json:"path"`
			Line     int    `json:"line"`
			Function string `json:"function"`
			Text     string `json:"text"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(payload), &raw); err != nil {
		return store.AIAnswer{}, fmt.Errorf("reading the agent's answer: %w", err)
	}
	answer := store.AIAnswer{Head: head, Overview: strings.TrimSpace(raw.Overview)}
	for _, f := range raw.Findings {
		kind := store.CommentKind(f.Severity)
		switch kind {
		case store.KindBlocking, store.KindQuestion, store.KindNit:
		case store.KindNote:
		default:
			kind = store.KindQuestion
		}
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%s", head, f.Path, f.Line, f.Text)))
		answer.Findings = append(answer.Findings, store.Finding{
			ID: hex.EncodeToString(sum[:8]), Severity: kind, Path: f.Path, Line: f.Line, Function: f.Function, Text: f.Text,
		})
	}
	return answer, nil
}

// openFindings are the last answer's findings the reviewer hasn't acted on.
func (r *review) openFindings() []store.Finding {
	if r.state.AI == nil {
		return nil
	}
	var out []store.Finding
	for _, f := range r.state.AI.Findings {
		if _, done := r.state.Findings[f.ID]; !done {
			out = append(out, f)
		}
	}
	return out
}

// keepFinding writes the finding into a draft comment of the reviewer's,
// to edit before it is theirs.
func (r *review) keepFinding(a *App) tea.Cmd {
	open := r.openFindings()
	if r.finding >= len(open) {
		return nil
	}
	return r.keep(a, open[r.finding])
}

// keep writes finding f into a draft comment of the reviewer's, to edit
// before it is theirs.
func (r *review) keep(a *App, f store.Finding) tea.Cmd {
	r.markFinding(f.ID, store.FindingKept)
	c := store.Comment{ID: newCommentID(), Path: f.Path, Side: store.SideHead, Line: f.Line, Kind: f.Severity}
	if d := r.diffs[f.Path]; d != nil && f.Line > 0 && f.Line <= len(d.newText) {
		c.Anchor = strings.TrimSpace(d.newText[f.Line-1])
	}
	r.openCompose(commentTitle(c), c, -1, f.Text)
	return a.save()
}

func (r *review) openFinding(a *App) tea.Cmd {
	open := r.openFindings()
	if r.finding >= len(open) {
		return nil
	}
	f := open[r.finding]
	if f.Path == "" {
		return nil
	}
	return r.openAtLine(a, f.Path, max(f.Line, 1))
}

func (r *review) dismissFinding(a *App) tea.Cmd {
	open := r.openFindings()
	if r.finding >= len(open) {
		return nil
	}
	f := open[r.finding]
	r.finding = min(r.finding, max(len(open)-2, 0))
	return r.dismiss(a, f)
}

func (r *review) dismiss(a *App, f store.Finding) tea.Cmd {
	r.markFinding(f.ID, store.FindingDismissed)
	return a.save()
}

func (r *review) markFinding(id string, st store.FindingState) {
	if r.state.Findings == nil {
		r.state.Findings = map[string]store.FindingState{}
	}
	r.state.Findings[id] = st
}

func (r *review) openAsk() tea.Cmd {
	in := textinput.New()
	in.Prompt = "> "
	in.Placeholder = "ask about this change"
	in.Focus()
	in.Cursor.SetMode(cursor.CursorStatic)
	r.askInput = &in
	return nil
}

func (r *review) askKey(a *App, msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		r.askInput = nil
	case "enter":
		q := strings.TrimSpace(r.askInput.Value())
		r.askInput = nil
		if q != "" {
			return r.ask(a, q)
		}
	default:
		in, cmd := r.askInput.Update(msg)
		r.askInput = &in
		return cmd
	}
	return nil
}

// aiStatus returns a short badge while an AI job runs in the background.
func (r *review) aiStatus(a *App) string {
	agent := string(a.opts.Config.AI.Agent)
	switch r.aiRun {
	case aiReviewing:
		return "ai reviewing (" + agent + ")…"
	case aiAsking:
		return "asking " + agent + "…"
	case aiIdle:
	}
	return ""
}

// aiLines is the card's ai pane and the line index of the selected finding
// within it, so the resume card can scroll the focused finding into view.
func (r *review) aiLines(a *App) ([]string, int) {
	s := a.styles
	w := max(a.width-8, 24)
	var lines []string
	cursorLine := 0
	ai := r.state.AI
	switch {
	case r.aiRun != aiIdle:
		lines = append(lines, s.muted.Render(r.aiStatus(a)))
	case r.aiErr != "":
		lines = append(lines, wrapIn(s.danger, "error: "+r.aiErr, w)...)
		if ai == nil {
			lines = append(lines, s.muted.Render("a runs an ai review · i asks a question"))
			return lines, 0
		}
	case ai == nil:
		if why := r.aiBlocked(a); why != "" {
			return append(lines, s.muted.Render(why)), 0
		}
		return append(lines, s.muted.Render("a runs an ai review · i asks a question")), 0
	}
	if ai == nil {
		return lines, 0
	}
	lines = append(lines, wrapIn(s.title, ai.Overview, w)...)
	lines = append(lines, "")
	open := r.openFindings()
	r.finding = min(r.finding, max(len(open)-1, 0))
	focused := false
	if f, _ := a.focusOf("card", cardPanes); f.name == "ai" {
		focused = true
	}
	for i, f := range open {
		mark, style := "?", s.warn
		switch f.Severity {
		case store.KindBlocking:
			mark, style = "!", s.danger
		case store.KindNit, store.KindNote:
			mark, style = "·", s.muted
		case store.KindQuestion:
		}
		where := f.Path
		if f.Line > 0 {
			where = fmt.Sprintf("%s:%d", f.Path, f.Line)
		}
		if f.Function != "" {
			where += " · " + f.Function
		}
		if i > 0 {
			lines = append(lines, "")
		}
		if i == r.finding {
			cursorLine = len(lines)
		}
		pointer := "  "
		textStyle := s.body
		if i == r.finding && focused {
			pointer = "▸ "
			textStyle = s.cursor.Bold(true)
		}
		header := s.accentBold.Render(pointer) + style.Bold(true).Render(mark+" "+string(f.Severity)) + s.muted.Render("  "+where)
		lines = append(lines, header)
		for _, wl := range wrapIn(textStyle, f.Text, max(w-4, 20)) {
			lines = append(lines, "    "+wl)
		}
	}
	meta := fmt.Sprintf("ran on %s · %s", short(ai.Head), count(len(open), "open finding"))
	model := ai.Model
	if model == "" {
		model = "default model"
	}
	meta += " · " + model
	if ai.Thinking != "" {
		meta += " (" + ai.Thinking + ")"
	}
	if r.opened != nil && ai.Head != r.opened.Commits.Head {
		meta += " · older than the head: a runs again"
	}
	lines = append(lines, "", s.muted.Render(meta))
	for _, q := range ai.Asked {
		lines = append(lines, "", s.muted.Render("you: ")+s.body.Render(clip(q.Question, max(w-6, 16))))
		lines = append(lines, wrapIn(s.body, q.Answer, w)...)
	}
	return lines, cursorLine
}
