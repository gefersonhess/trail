package reviewing

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/gefersonhess/trail/internal/protocol"
)

// errPartial is a comment whose lines GitHub counts from the whole change's
// base, or a review that would say it read all of it.
var errPartial = errors.New("only some of the commits are on screen: show the whole change to send this")

// commitRun is the commits from First to Last, oldest first. They may be the
// same one.
type commitRun struct {
	First string `json:"first"`
	Last  string `json:"last"`
}

type commitsPart struct {
	Commits []protocol.Commit `json:"commits"`
	// Since is how many came after the last review, when that one's head is
	// among them.
	Since *int       `json:"since,omitempty"`
	Run   *commitRun `json:"run,omitempty"`
}

func (s *Session) commitsPart() commitsPart {
	out := commitsPart{Commits: s.commits, Run: s.shown.run}
	if i := s.commitAt(s.state.ReviewedHead); i >= 0 {
		since := len(s.commits) - 1 - i
		out.Since = &since
	}
	return out
}

func (s *Session) commitAt(id string) int {
	return slices.IndexFunc(s.commits, func(c protocol.Commit) bool { return c.ID == id })
}

// changeRun reviews only some of the commits, or all of them when run is empty.
func (s *Session) changeRun(ctx context.Context, run commitRun) (any, error) {
	var err error
	s.locked(func() {
		first, last := s.commitAt(run.First), s.commitAt(run.Last)
		switch {
		case s.shown == nil:
			err = errNotOpen
		case run == commitRun{}:
			s.run = nil
			s.openOther(ctx)
		case first < 0 || last < first:
			err = fmt.Errorf("%w: those commits are not in this change", ErrAsk)
		default:
			s.run = &run
			s.openOther(ctx)
		}
	})
	return struct{}{}, err
}

// openOther opens what was just chosen. What was opening behind the screen is
// of something else.
func (s *Session) openOther(ctx context.Context) {
	if s.next != nil {
		s.close(ctx, s.next.Opened.Review)
		s.next = nil
	}
	s.skipped = ""
	s.openNewer(ctx)
}

// isOlder says that what is on screen ends before the head, whose lines GitHub
// counts a thread's place in.
func (s *Session) isOlder() bool {
	return s.shown != nil && s.shown.run != nil && s.shown.run.Last != s.head
}

func (s *Session) partial() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shown != nil && s.shown.run != nil
}
