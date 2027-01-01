package tui

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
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
	case a.opts.Shared:
		if a.opts.Discuss != nil {
			return "trail runs no agent here: i discusses this with the session's agent"
		}
		return "open Trail beside a session's chat to discuss this with its agent"
	case a.opts.Agent == nil || cfg.AI.Agent == config.AgentNone:
		return "no AI agent: choose one in settings"
	case r.target.Pull != nil:
		if h, ok := cfg.Host(r.target.Pull.Host); !ok || !h.AI {
			return r.target.Pull.Host + " doesn't allow its code to go to the AI: allow it in settings"
		}
	case r.Opened == nil:
		return "the review isn't open yet"
	}
	return ""
}

// runAI asks the agent for an overview and findings, given the projections,
// the paths and the diffs (ADR 0020).
func (r *review) runAI(a *App) tea.Cmd {
	if a.hasChat() {
		cmd := r.openDiscuss(a, askContext{label: wholeChange})
		if r.popup != nil && r.popup.kind == popupDiscuss {
			r.popup.text = newTextLine("Review this change and suggest comments on it.")
			if r.awayMaterial() != "" {
				r.popup.text = newTextLine("Write me a catch-up note: what happened here since my last visit, and what waits for me. Suggest it as the overview.")
			}
		}
		return cmd
	}
	if why := r.aiBlocked(a); why != "" {
		a.refuse("run the AI", why)
		return nil
	}
	if r.aiRun != aiIdle {
		return nil
	}
	r.aiRun = aiReviewing
	r.aiErr = ""
	aiCfg := a.opts.Config.AI
	head := r.Opened.Commits.Head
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

const wholeChange = "whole change"

type askContext struct {
	// label is the short chip shown in the palette and saved on store.Asked.
	label string
	// extra is the code or finding snippet injected into askPrompt.
	extra string
}

func (r *review) ask(a *App, ctx askContext, question string) tea.Cmd {
	if why := r.aiBlocked(a); why != "" {
		a.refuse("ask the AI", why)
		return nil
	}
	if r.aiRun != aiIdle {
		a.warn("wait for the current AI run to finish")
		return nil
	}
	r.aiRun = aiAsking
	r.aiErr = ""
	ctxLabel := ""
	if ctx.extra != "" {
		ctxLabel = ctx.label
	}
	r.ai.pendingQuestion = question
	r.ai.pendingContext = ctxLabel
	aiCfg := a.opts.Config.AI
	material := r.material(a)
	var before []store.Asked
	if r.State.AI != nil {
		before = r.State.AI.Asked
	}
	return a.do(func(ctxRun context.Context) tea.Msg {
		diffs, err := r.diffText(ctxRun, a)
		if err != nil {
			return askedMsg{err: err}
		}
		out, err := a.opts.Agent(ctxRun, aiCfg, askPrompt(material, diffs, before, ctx, question))
		if err != nil {
			return askedMsg{err: fmt.Errorf("asking the agent: %w", err)}
		}
		return askedMsg{asked: store.Asked{Context: ctxLabel, Question: question, Answer: strings.TrimSpace(out)}}
	})
}

func (r *review) updateAI(a *App, msg tea.Msg) tea.Cmd {
	r.aiRun = aiIdle
	r.ai.pendingQuestion = ""
	r.ai.pendingContext = ""
	switch msg := msg.(type) {
	case aiMsg:
		if msg.err != nil {
			r.aiErr = errorText(msg.err)
			a.fail("finish the AI review", msg.err)
			return nil
		}
		r.aiErr = ""
		answer := msg.answer
		if r.State.AI != nil && r.State.AI.Head == answer.Head {
			answer.Asked = r.State.AI.Asked
		}
		r.State.AI = &answer
		return tea.Batch(a.save(), r.syncPreview(a))
	case askedMsg:
		if msg.err != nil {
			r.aiErr = errorText(msg.err)
			a.fail("get the AI's answer", msg.err)
			return nil
		}
		r.aiErr = ""
		if r.State.AI == nil {
			r.State.AI = &store.AIAnswer{Head: r.Opened.Commits.Head}
		}
		r.State.AI.Asked = append(r.State.AI.Asked, msg.asked)
		if r.popup != nil && r.popup.kind == popupAsk {
			r.popup.follow = true
		}
		return a.save()
	}
	return nil
}

// material is what the prompt says about the review besides the diffs.
func (r *review) material(a *App) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Review: %s\n", r.title())
	if r.Pull != nil && strings.TrimSpace(r.Pull.Body) != "" {
		fmt.Fprintf(&b, "\nThe pull request's description:\n%s\n", strings.TrimSpace(r.Pull.Body))
	}
	if r.projections != nil {
		data, err := json.Marshal(r.projections)
		if err == nil {
			fmt.Fprintf(&b, "\nWhat the change does to the public API and the dependencies:\n%s\n", data)
		}
	}
	b.WriteString(r.awayMaterial())
	if paths := r.PathList(); len(paths) > 0 {
		b.WriteString("\nPaths from entry points to the changed functions:\n")
		for _, p := range paths {
			fmt.Fprintf(&b, "- %s\n%s\n", r.PathName(p), r.pathTree(p))
		}
	}
	return b.String()
}

// pathTree is p's calls as text, each function under its caller.
func (r *review) pathTree(p protocol.Path) string {
	names := make([]string, 0, len(p.Rows))
	for _, row := range p.Rows {
		n := r.Nodes[row.Node]
		names = append(names, strings.Repeat("  ", row.Depth)+n.Short+" ("+string(n.Status)+")")
	}
	return strings.Join(names, "\n")
}

// diffText asks for each changed file's diff and writes it as unified lines.
func (r *review) diffText(ctx context.Context, a *App) (string, error) {
	var b strings.Builder
	files := r.Opened.Files
	cut := 0
	for i, f := range files {
		if i >= promptFiles || b.Len() > promptBytes {
			cut = len(files) - i
			break
		}
		var result protocol.FileDiffResult
		err := a.request(ctx, protocol.MethodReviewFileDiff, map[string]any{"review": r.Opened.Review, "path": f.Path}, &result)
		if err != nil {
			return "", fmt.Errorf("reading a diff for the agent: %w", err)
		}
		fmt.Fprintf(&b, "\n--- %s\n%s", f.Path, unified(newDiffDoc(f.Path, result).lines))
	}
	if cut > 0 {
		fmt.Fprintf(&b, "\n(%d more files are left out: the change is too big for one prompt.)\n", cut)
	}
	return b.String(), nil
}

// unified writes diff lines as unified ones with their line numbers.
func unified(lines []diffLine) string {
	var b strings.Builder
	for _, l := range lines {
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
	return b.String()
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

func askPrompt(material, diffs string, before []store.Asked, ctx askContext, question string) string {
	var b strings.Builder
	b.WriteString("You help a person review a change. Answer their question about it in a few sentences of plain text, naming files and lines where it helps.\n\n")
	b.WriteString(material)
	b.WriteString("\nThe diff:\n" + diffs)
	for _, q := range before {
		if q.Context != "" {
			fmt.Fprintf(&b, "\nThey asked (about %s): %s\nYou answered: %s\n", q.Context, q.Question, q.Answer)
		} else {
			fmt.Fprintf(&b, "\nThey asked: %s\nYou answered: %s\n", q.Question, q.Answer)
		}
	}
	if ctx.extra != "" {
		fmt.Fprintf(&b, "\nFocused context (%s):\n%s\n", ctx.label, ctx.extra)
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
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%s", head, f.Path, f.Line, f.Text)))
		answer.Findings = append(answer.Findings, store.Finding{
			ID: hex.EncodeToString(sum[:8]), Severity: findingKind(f.Severity), Path: f.Path, Line: f.Line, Function: f.Function, Text: f.Text,
		})
	}
	return answer, nil
}

// openFindings are the last answer's findings the reviewer hasn't acted on.
func (r *review) openFindings() []store.Finding {
	if r.State.AI == nil {
		return nil
	}
	var out []store.Finding
	for _, f := range r.State.AI.Findings {
		if _, done := r.State.Findings[f.ID]; !done {
			out = append(out, f)
		}
	}
	return out
}

// keep makes finding f a draft comment of the reviewer's: in its own words
// when it was written as a comment, else in the comment box, to edit first.
func (r *review) keep(a *App, f store.Finding) tea.Cmd {
	if f.Suggested {
		return r.keepAsIs(a, f)
	}
	return r.keepEditing(a, f)
}

func (r *review) keepEditing(a *App, f store.Finding) tea.Cmd {
	r.markFinding(f, store.FindingKept)
	c := r.commentOf(f)
	r.openCompose(commentTitle(c), c, -1, f.Text)
	r.popup.text.Edit()
	return a.save()
}

func (r *review) commentOf(f store.Finding) store.Comment {
	c := store.Comment{ID: reviewing.NewCommentID(), Finding: f.ID, Path: f.Path, Side: store.SideHead, Line: f.Line, EndLine: f.EndLine, Kind: f.Severity}
	if t, ok := r.threadByID(f.Thread); ok && len(t.Comments) > 0 {
		c.ReplyTo = reviewing.ReplyTo(t)
		return c
	}
	last := max(f.Line, f.EndLine)
	if d := r.diffs[f.Path]; d != nil && last > 0 && last <= len(d.newText) {
		c.Anchor = strings.TrimSpace(d.newText[last-1])
	}
	return c
}

// shownKind is the kind finding f shows: its comment's, once the reviewer
// kept it, since they may have changed it.
func (r *review) shownKind(f store.Finding) store.CommentKind {
	for _, c := range r.State.Comments {
		if c.Finding == f.ID {
			return c.Kind
		}
	}
	return f.Severity
}

func (r *review) dismiss(a *App, f store.Finding) tea.Cmd {
	r.markFinding(f, store.FindingDismissed)
	return a.save()
}

func (r *review) markFinding(f store.Finding, st store.FindingState) {
	if r.State.Findings == nil {
		r.State.Findings = map[string]store.FindingState{}
	}
	prev, hadPrev := r.State.Findings[f.ID]
	r.ai.undo = append(r.ai.undo, findingUndo{id: f.ID, prev: prev, hadPrev: hadPrev, where: findingWhere(f)})
	r.State.Findings[f.ID] = st
}

// undoFinding reverses the last keep or dismiss action on an AI finding.
func (r *review) undoFinding(a *App) tea.Cmd {
	if len(r.ai.undo) == 0 {
		a.warn("nothing to undo")
		return nil
	}
	last := r.ai.undo[len(r.ai.undo)-1]
	r.ai.undo = r.ai.undo[:len(r.ai.undo)-1]
	r.State.Comments = slices.DeleteFunc(r.State.Comments, func(c store.Comment) bool {
		f, ok := r.findingByID(last.id)
		return ok && f.Suggested && c.Finding == last.id && !c.Sent && c.Body == f.Text
	})
	if last.hadPrev {
		if r.State.Findings == nil {
			r.State.Findings = map[string]store.FindingState{}
		}
		r.State.Findings[last.id] = last.prev
	} else {
		delete(r.State.Findings, last.id)
	}
	for i, it := range r.railItems() {
		if it.kind == railFinding && it.findingID == last.id {
			r.wb.cursor = i
			r.wb.previewTop = 0
			break
		}
	}
	a.done("undid triage on " + last.where)
	return tea.Batch(a.save(), r.syncPreview(a))
}

func (r *review) currentAskContext(a *App) askContext {
	if r.diffFocused(a) {
		dl := r.lines(a)
		st := r.pv.current()
		if len(dl) == 0 || st.file == "" {
			return askContext{label: wholeChange}
		}
		from, to := r.pv.selection()
		from = max(0, min(from, len(dl)-1))
		to = max(from, min(to, len(dl)-1))
		_, startLine := sideOf(dl[from])
		_, endLine := sideOf(dl[to])
		label := st.file
		switch {
		case startLine > 0 && endLine > startLine:
			label = fmt.Sprintf("%s:%d-%d", st.file, startLine, endLine)
		case startLine > 0:
			label = fmt.Sprintf("%s:%d", st.file, startLine)
		}
		if st.node != nil && st.node.Short != "" {
			label += " · " + st.node.Short
		}
		lo, hi := from, to
		if lo == hi {
			lo = max(0, from-5)
			hi = min(len(dl)-1, to+5)
		}
		extra := strings.TrimRight(unified(dl[lo:hi+1]), "\n")
		if fs := r.lineFindingsUnder(st.file, dl[from:to+1]); len(fs) > 0 && fs[0].Suggested {
			extra += "\n\nYour suggestion there: " + fs[0].Text
		}
		return askContext{label: label, extra: extra}
	}
	cur := r.currentRailItem()
	if cur.kind == railFinding {
		f, ok := r.findingByID(cur.findingID)
		if !ok {
			return askContext{label: wholeChange}
		}
		label := "finding · " + findingWhere(f)
		if f.Function != "" {
			label += " · " + f.Function
		}
		var b strings.Builder
		fmt.Fprintf(&b, "AI finding (%s) at %s: %s\n", f.Severity, findingWhere(f), f.Text)
		if doc := r.diffs[f.Path]; doc != nil && len(doc.lines) > 0 {
			target := findingLineIndex(doc.lines, f.Line)
			lo := max(0, target-5)
			hi := min(len(doc.lines)-1, target+5)
			b.WriteString("\nCode around the finding:\n" + unified(doc.lines[lo:hi+1]))
		}
		return askContext{label: label, extra: strings.TrimSpace(b.String())}
	}
	return r.railAskContext(a, cur)
}

func (r *review) railAskContext(a *App, cur railItem) askContext {
	paths := r.PathList()
	switch {
	case cur.kind == railThread:
		if t, ok := r.threadByID(cur.threadID); ok {
			return threadAskContext(t)
		}
	case cur.kind == railPath && cur.path < len(paths):
		p := paths[cur.path]
		return askContext{label: "path · " + r.PathName(p), extra: r.pathTree(p)}
	case cur.kind == railStep:
		st := r.pv.current()
		if st.node == nil {
			break
		}
		own := slices.DeleteFunc(slices.Clone(r.lines(a)), func(l diffLine) bool { return l.dim })
		return askContext{label: st.file + " · " + st.node.Short, extra: strings.TrimRight(unified(own), "\n")}
	}
	return askContext{label: wholeChange}
}

func threadAskContext(t forge.Thread) askContext {
	label := "thread · " + t.Path
	if t.Line > 0 {
		label += fmt.Sprintf(":%d", t.Line)
	}
	said := make([]string, 0, len(t.Comments))
	for _, c := range t.Comments {
		said = append(said, c.Author+": "+strings.TrimSpace(strings.ReplaceAll(c.Body, "\r\n", "\n")))
	}
	return askContext{label: label, extra: strings.Join(said, "\n\n")}
}

func (r *review) openAsk(a *App) tea.Cmd {
	return r.openAskAbout(a, r.currentAskContext(a))
}

func (r *review) openAskAbout(a *App, ctx askContext) tea.Cmd {
	if a.hasChat() {
		return r.openDiscuss(a, ctx)
	}
	if why := r.aiBlocked(a); why != "" {
		a.refuse("ask the AI", why)
		return nil
	}
	r.popup = &popup{
		kind:      popupAsk,
		title:     "ask ai",
		text:      newAskLine(),
		askCtx:    ctx,
		askScoped: ctx.extra != "",
		follow:    true,
	}
	return nil
}

func (r *review) askPopupKey(a *App, msg tea.KeyMsg) tea.Cmd {
	p := r.popup
	switch msg.String() {
	case "tab":
		if p.askCtx.extra != "" {
			p.askScoped = !p.askScoped
		}
		return nil
	case "up":
		p.follow = false
		p.top = max(p.top-1, 0)
		return nil
	case "down":
		p.follow = false
		p.top++
		return nil
	case "ctrl+u", "pgup":
		p.follow = false
		p.top = max(p.top-8, 0)
		return nil
	case "ctrl+d", "pgdown":
		p.follow = false
		p.top += 8
		return nil
	case "enter":
		q := strings.TrimSpace(p.text.Value())
		if q == "" {
			return nil
		}
		if r.aiRun != aiIdle {
			a.warn("wait for the current AI run to finish")
			return nil
		}
		ctx := askContext{label: wholeChange}
		if p.askScoped {
			ctx = p.askCtx
		}
		p.text = newAskLine()
		p.follow = true
		return r.ask(a, ctx, q)
	}
	switch p.text.key(a, msg) {
	case textClosed:
		r.popup = nil
	case textLeft:
		switch msg.String() {
		case "j":
			p.follow = false
			p.top++
		case "k":
			p.follow = false
			p.top = max(p.top-1, 0)
		}
	case textUsed:
	}
	return nil
}

func newAskLine() *textBox {
	t := newTextLine("")
	t.Placeholder = "ask about this change"
	return t
}

func (r *review) askPopupBody(a *App, p *popup, w, height int) ([]string, [][2]string) {
	s := a.styles
	innerW := max(w-4, 24)

	var history []string
	if r.State.AI != nil {
		for i, q := range r.State.AI.Asked {
			if i > 0 {
				history = append(history, "")
			}
			who := s.accentBold.Render("you")
			if q.Context != "" {
				who += s.muted.Render(" · " + q.Context)
			}
			history = append(history, who)
			for _, wl := range wrapIn(s.body, q.Question, max(innerW-2, 20)) {
				history = append(history, "  "+wl)
			}
			history = append(history, s.ai.Bold(true).Render("ai"))
			for _, wl := range s.markdown(q.Answer, max(innerW-2, 20)) {
				history = append(history, "  "+wl)
			}
		}
	}
	if r.aiRun == aiAsking && r.ai.pendingQuestion != "" {
		if len(history) > 0 {
			history = append(history, "")
		}
		who := s.accentBold.Render("you")
		if r.ai.pendingContext != "" {
			who += s.muted.Render(" · " + r.ai.pendingContext)
		}
		history = append(history, who)
		for _, wl := range wrapIn(s.body, r.ai.pendingQuestion, max(innerW-2, 20)) {
			history = append(history, "  "+wl)
		}
		history = append(history, s.muted.Render("  "+r.aiStatus(a)))
	}
	if r.aiErr != "" {
		if len(history) > 0 {
			history = append(history, "")
		}
		history = append(history, wrapIn(s.danger, "✗ "+r.aiErr, innerW)...)
	}
	if len(history) == 0 {
		history = []string{
			s.muted.Render("Ask a question about this change. Answers stay saved for this review."),
		}
	}

	maxHist := max(min(height-10, 18), 5)
	if len(history) <= maxHist {
		p.top = 0
	} else {
		maxTop := len(history) - maxHist
		if p.follow {
			p.top = maxTop
		} else {
			p.top = max(0, min(p.top, maxTop))
		}
		history = history[p.top:min(p.top+maxHist, len(history))]
	}

	ctxLabel := wholeChange
	if p.askScoped && p.askCtx.label != "" {
		ctxLabel = p.askCtx.label
	}
	ctxLine := s.muted.Render("ctx  ") + s.accentBold.Render(clip(ctxLabel, max(innerW-6, 16)))

	body := []string{ctxLine, s.border.Render(strings.Repeat("─", innerW))}
	body = append(body, history...)
	body = append(body, s.border.Render(strings.Repeat("─", innerW)), s.body.Render("> ")+p.text.line(s, innerW-2), "")
	keys := [][2]string{{"⏎", "ask"}, {"ctrl+u/d", "scroll"}}
	keys = append(keys, p.text.keys("close")...)
	if p.askCtx.extra != "" {
		keys = slices.Insert(keys, 1, [2]string{"tab", "context"})
	}
	return body, keys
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

// aiOverviewLines renders the AI summary section inside the overview pane.
func (r *review) aiOverviewLines(a *App, w int) []string {
	s := a.styles
	full := w
	w = max(min(w, proseMax), 24)
	var lines []string
	ai := r.State.AI
	if r.aiRun != aiIdle {
		lines = append(lines, s.muted.Render(r.aiStatus(a)))
	}
	if r.aiErr != "" {
		lines = append(lines, wrapIn(s.danger, "✗ "+r.aiErr, w)...)
	}
	if ai == nil {
		if r.aiRun != aiIdle {
			return lines
		}
		if r.aiErr != "" {
			return append(lines, s.muted.Render("a runs an ai review · i asks a question"))
		}
		if a.opts.Config.AI.Agent == config.AgentNone || a.opts.Agent == nil {
			return nil
		}
		if why := r.aiBlocked(a); why != "" {
			return []string{s.muted.Render(why)}
		}
		return []string{s.muted.Render("a runs an ai review · i asks a question")}
	}
	if ai.Overview != "" {
		lines = append(lines, s.markdown(ai.Overview, full)...)
	}
	open := r.openFindings()
	var parts []string
	switch {
	case len(open) > 0:
		parts = append(parts, count(len(open), "open finding")+severityCounts(open))
	case len(ai.Findings) > 0:
		parts = append(parts, "all findings triaged")
	default:
		parts = append(parts, "no findings")
	}
	if len(ai.Asked) > 0 {
		parts = append(parts, fmt.Sprintf("%d asked", len(ai.Asked)))
	}
	model := ai.Model
	if model == "" {
		model = "default model"
	}
	if ai.Thinking != "" {
		model += " (" + ai.Thinking + ")"
	}
	parts = append(parts, "ran on "+short(ai.Head), model)
	meta := strings.Join(parts, " · ")
	if r.Opened != nil && ai.Head != r.Opened.Commits.Head {
		meta += " · older than the head: a runs again"
	}
	lines = append(lines, s.muted.Render(meta))
	for _, f := range open[:min(len(open), 3)] {
		mark, sevStyle := findingStyle(s, r.shownKind(f))
		where := "  " + findingWhere(f)
		text := clip(firstLine(f.Text), max(w-lipgloss.Width(where)-4, 12))
		lines = append(lines, sevStyle.Bold(true).Render("  "+mark+" ")+s.body.Render(text)+s.muted.Render(where))
	}
	if len(open) > 3 {
		lines = append(lines, s.muted.Render(fmt.Sprintf("  +%d more under needs you · A goes to the first", len(open)-3)))
	}
	for _, f := range ai.Findings {
		if r.State.Findings[f.ID] != store.FindingKept {
			continue
		}
		kind := r.shownKind(f)
		mark, sevStyle := findingStyle(s, kind)
		lines = append(lines, sevStyle.Render("  "+mark+" "+string(kind))+s.ok.Render(" ✓ kept")+s.muted.Render("  "+findingWhere(f)))
	}
	return lines
}

// aiCounts is what the ai section's header says: the open findings and
// their severities.
func (r *review) aiCounts() string {
	if r.State.AI == nil {
		return ""
	}
	open := r.openFindings()
	if len(open) == 0 {
		return "no open findings"
	}
	return fmt.Sprintf("%d open", len(open)) + severityCounts(open)
}

func severityCounts(findings []store.Finding) string {
	var blocking, question, nit int
	for _, f := range findings {
		switch f.Severity {
		case store.KindBlocking:
			blocking++
		case store.KindQuestion:
			question++
		case store.KindNit, store.KindNote:
			nit++
		}
	}
	var bits []string
	if blocking > 0 {
		bits = append(bits, fmt.Sprintf("!%d", blocking))
	}
	if question > 0 {
		bits = append(bits, fmt.Sprintf("?%d", question))
	}
	if nit > 0 {
		bits = append(bits, fmt.Sprintf("·%d", nit))
	}
	if len(bits) == 0 {
		return ""
	}
	return " (" + strings.Join(bits, " ") + ")"
}
