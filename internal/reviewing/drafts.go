package reviewing

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
)

func NewCommentID() string { return strconv.FormatInt(time.Now().UnixNano(), 36) }

// Unsent are the comments not sent yet, as indices into comments: blocking,
// questions, nits and notes, then replies. Those left out come last.
func Unsent(comments []store.Comment) []int {
	out := []int{}
	for i, c := range comments {
		if !c.Sent {
			out = append(out, i)
		}
	}
	slices.SortStableFunc(out, func(a, b int) int {
		left := func(i int) int {
			if comments[i].Unselected {
				return 1
			}
			return 0
		}
		return cmp.Or(cmp.Compare(left(a), left(b)), cmp.Compare(sendOrder(comments[a]), sendOrder(comments[b])))
	})
	return out
}

// Selected are the comments that go with the next send.
func Selected(comments []store.Comment) []store.Comment {
	var out []store.Comment
	for _, i := range Unsent(comments) {
		if c := comments[i]; !c.Unselected {
			out = append(out, c)
		}
	}
	return out
}

// sendOrder is the place of a comment among the sent: 0 blocking, 1 questions, 2
// nits and notes, 3 replies.
func sendOrder(c store.Comment) int {
	switch {
	case c.ReplyTo != "":
		return 3
	case c.Kind == store.KindBlocking:
		return 0
	case c.Kind == store.KindQuestion:
		return 1
	}
	return 2
}

// MarkSent takes the comments GitHub has out of the drafts. Until it answers
// they stay drafts, so a failure loses none and nothing goes out twice.
func MarkSent(comments []store.Comment, ids ...string) {
	for i, c := range comments {
		if slices.Contains(ids, c.ID) {
			comments[i].Sent = true
		}
	}
}

// Reviewed says a review went out at head, and clears what was said in it, so
// that sending again doesn't say it twice.
func Reviewed(st *store.ReviewState, head string) {
	st.ReviewedHead, st.Body, st.Verdict = head, "", store.VerdictNone
}

// NothingToSend reports whether GitHub would get an empty review.
func NothingToSend(st store.ReviewState) bool {
	return st.Body == "" && VerdictOf(st) == store.VerdictComment && len(Selected(st.Comments)) == 0
}

// VerdictOf is the state's verdict, a comment until the reviewer picks one.
func VerdictOf(st store.ReviewState) store.Verdict {
	return cmp.Or(st.Verdict, store.VerdictComment)
}

// ReplyTo names t in a comment's ReplyTo, as "thread:comment".
func ReplyTo(t forge.Thread) string {
	return t.ID + ":" + strconv.FormatInt(t.Comments[0].ID, 10)
}

// ThreadOf is the thread's id in a comment's ReplyTo.
func ThreadOf(replyTo string) string {
	id, _, _ := strings.Cut(replyTo, ":")
	return id
}

// WaitsOnYou reports whether the last word in t is somebody else's than
// viewer's, the reviewer's own name on the host.
func WaitsOnYou(t forge.Thread, viewer string) bool {
	return !t.Resolved && len(t.Comments) > 0 && (viewer == "" || t.Comments[len(t.Comments)-1].Author != viewer)
}

// ThreadGroup is the group a thread is listed under: 0 waiting on the
// reviewer, 1 waiting on somebody else, 2 resolved.
func ThreadGroup(t forge.Thread, viewer string) int {
	switch {
	case t.Resolved:
		return 2
	case WaitsOnYou(t, viewer):
		return 0
	}
	return 1
}

// suggestionFence opens a code suggestion. GitHub reads one only from a fence
// that starts its line.
var suggestionFence = regexp.MustCompile("(?m)^ {0,3}(?:```+|~~~+)suggestion\\b.*$")

func HasSuggestion(body string) bool { return suggestionFence.MatchString(body) }

// Written is c with body as its text, and the lines a suggestion in it is
// for, which are those c is on. Editing a suggestion doesn't change which
// those are. What an agent suggested is the reviewer's own from then on, and
// goes with the next send.
func Written(c store.Comment, body string, on []string) store.Comment {
	c.Body = body
	if c.Suggested {
		c.Suggested, c.Unselected = false, false
	}
	switch {
	case c.ReplyTo != "" || !HasSuggestion(body):
		c.Replaces = nil
	case c.Replaces == nil:
		c.Replaces = on
	}
	return c
}

// Covered are the lines of the new version c is on, or nil when they aren't
// known.
func Covered(c store.Comment, newLines []string) []string {
	last := max(c.Line, c.EndLine)
	if c.Side != store.SideHead || c.Line < 1 || last > len(newLines) {
		return nil
	}
	return slices.Clone(newLines[c.Line-1 : last])
}

// Follows reports whether c is a draft that moves with the text of its
// line. A reply belongs to its thread instead.
func Follows(c store.Comment) bool {
	return !c.Sent && c.ReplyTo == "" && (c.Anchor != "" || c.Replaces != nil)
}

// PlaceComments moves the drafts on path to where their text is in the file,
// whose lines text gives for each side, nil when the file is gone. It reports
// whether any moved. A draft whose text is gone keeps its line and is in
// adrift. A suggestion needs all of the lines it replaces, since applying it
// would undo a change to any.
func PlaceComments(comments []store.Comment, adrift map[string]bool, path string, text func(store.Side) []string) bool {
	moved := false
	for i := range comments {
		c := &comments[i]
		if c.Path != path || !Follows(*c) {
			continue
		}
		last, now := max(c.Line, c.EndLine), 0
		switch {
		case text == nil:
		case c.Replaces != nil:
			now = nearestRun(text(c.Side), c.Replaces, last)
		default:
			now = NearestLine(text(c.Side), c.Anchor, last)
		}
		if now == 0 {
			adrift[c.ID] = true
			continue
		}
		delete(adrift, c.ID)
		if now == last {
			continue
		}
		c.Line = max(c.Line+now-last, 1)
		if c.EndLine != 0 {
			c.EndLine = now
		}
		moved = true
	}
	return moved
}

// NearestLine is the line closest to line from that reads text, or 0.
func NearestLine(lines []string, text string, from int) int {
	found := 0
	for i, l := range lines {
		if strings.TrimSpace(l) == text && (found == 0 || max(i+1-from, from-i-1) < from-found) {
			found = i + 1
		}
	}
	return found
}

// nearestRun is the last line of the run of lines that reads want and ends
// closest to line from, or 0.
func nearestRun(lines, want []string, from int) int {
	found := 0
	for end := len(want); end <= len(lines); end++ {
		if slices.Equal(lines[end-len(want):end], want) && (found == 0 || max(end-from, from-end) < from-found) {
			found = end
		}
	}
	return found
}

// Body is what GitHub shows of c: the kind first, so the author knows a nit
// from a blocker.
func Body(c store.Comment) string {
	switch c.Kind {
	case store.KindBlocking, store.KindQuestion, store.KindNit:
		return after("**"+string(c.Kind)+"**:", c.Body)
	case store.KindNote:
	}
	return c.Body
}

// after puts body behind what introduces it, on lines of its own when it
// starts with a suggestion.
func after(intro, body string) string {
	if at := suggestionFence.FindStringIndex(body); at != nil && at[0] == 0 {
		return intro + "\n\n" + body
	}
	return intro + " " + body
}

// Markdown is the review as text to paste anywhere. Label says what it is of.
func Markdown(st store.ReviewState, label string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%s** · %s\n\n", VerdictOf(st), label)
	if st.Body != "" {
		b.WriteString(st.Body + "\n\n")
	}
	for _, c := range Selected(st.Comments) {
		line := strconv.Itoa(c.Line)
		if c.EndLine > c.Line {
			line += "-" + strconv.Itoa(c.EndLine)
		}
		b.WriteString(after(fmt.Sprintf("- `%s:%s`", c.Path, line), Body(c)) + "\n")
	}
	return b.String()
}
