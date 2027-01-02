package reviewing

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
)

// Poster sends what a reviewer wrote to a pull request at the commit they
// read, and only when they ask for it.
type Poster struct {
	Forge  *forge.Client
	Repo   string
	Number int
	Head   string
}

// clockSkew is how far GitHub's clock may be behind this one's.
const clockSkew = time.Minute

// ErrUnsure says that GitHub may have taken a review without saying so.
var ErrUnsure = errors.New("GitHub didn't answer, so it may have the review already: look at the pull request before you send it again")

// Review sends each reply to its thread, then the selected comments and the
// body as one review. The review goes last: once it is out, nothing is left
// that could fail and have it sent again. It returns the comments GitHub took,
// also with an error.
func (p Poster) Review(ctx context.Context, st store.ReviewState, adrift map[string]bool) (url string, sent []string, err error) {
	event := map[store.Verdict]forge.Event{
		store.VerdictComment: forge.EventComment, store.VerdictApprove: forge.EventApprove,
		store.VerdictRequestChanges: forge.EventRequestChanges, store.VerdictDraft: forge.EventPending,
	}[VerdictOf(st)]
	review := forge.NewReview{Commit: p.Head, Body: st.Body, Event: event}
	var inReview []string
	for _, c := range Selected(st.Comments) {
		switch {
		case c.ReplyTo != "":
			if err := p.Comment(ctx, c); err != nil {
				return "", sent, err
			}
			sent = append(sent, c.ID)
			continue
		case adrift[c.ID]:
			// GitHub would put it on whatever is on that line now.
			review.Body = strings.TrimSpace(review.Body + "\n\n" + after(fmt.Sprintf("`%s:%d`", c.Path, max(c.Line, c.EndLine)), Body(c)))
		default:
			review.Comments = append(review.Comments, newComment(c))
		}
		inReview = append(inReview, c.ID)
	}
	started := time.Now()
	url, err = p.Forge.SubmitReview(ctx, p.Repo, p.Number, review)
	if errors.Is(err, forge.ErrNoAnswer) {
		if taken, checkErr := p.taken(ctx, started); checkErr != nil || !taken {
			return "", sent, fmt.Errorf("%w (%w)", ErrUnsure, errors.Join(err, checkErr))
		}
		err = nil
	}
	if err != nil {
		return "", sent, err
	}
	return url, append(sent, inReview...), nil
}

// taken reports whether GitHub has a review of the reviewer's from after
// started. One left as a draft on GitHub has no time.
func (p Poster) taken(ctx context.Context, started time.Time) (bool, error) {
	pull, viewer, err := p.Forge.Pull(ctx, p.Repo, p.Number)
	if err != nil {
		return false, err
	}
	for _, r := range pull.Reviews {
		if r.Author == viewer && r.Commit == p.Head && r.SubmittedAt.After(started.Add(-clockSkew)) {
			return true, nil
		}
	}
	return false, nil
}

// Comment posts c at once, as a thread of its own or a reply to one.
func (p Poster) Comment(ctx context.Context, c store.Comment) error {
	if c.ReplyTo == "" {
		return p.Forge.PostComment(ctx, p.Repo, p.Number, p.Head, newComment(c))
	}
	_, id, _ := strings.Cut(c.ReplyTo, ":")
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return fmt.Errorf("reading the thread's comment id: %w", err)
	}
	return p.Forge.Reply(ctx, p.Repo, p.Number, n, c.Body)
}

func newComment(c store.Comment) forge.NewComment {
	side := forge.SideRight
	if c.Side == store.SideBase {
		side = forge.SideLeft
	}
	n := forge.NewComment{Path: c.Path, Side: side, Line: max(c.Line, c.EndLine), Body: Body(c)}
	if c.EndLine > c.Line {
		n.StartLine = c.Line
	}
	return n
}
