package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Key names a review's state. A pull request's key is its host, repository
// and number; a local review's is the repository and the two names it was
// opened with. Neither changes when a branch moves, so state survives
// pushes and rebases.
type Key string

func PullKey(host, repo string, number int) Key {
	return Key("pull:" + host + "/" + repo + "#" + strconv.Itoa(number))
}

// DiscussionKey names a discussion's review state. Discussions share their
// numbers with pull requests, so the key says which it is.
func DiscussionKey(host, repo string, number int) Key {
	return Key("discussion:" + host + "/" + repo + "#" + strconv.Itoa(number))
}

func LocalKey(repoPath, base, head string) Key {
	return Key("local:" + repoPath + ":" + base + ".." + head)
}

type Verdict string

const (
	VerdictNone           Verdict = ""
	VerdictComment        Verdict = "comment"
	VerdictApprove        Verdict = "approve"
	VerdictRequestChanges Verdict = "request-changes"
	VerdictDraft          Verdict = "draft"
)

type CommentKind string

const (
	KindBlocking CommentKind = "blocking"
	KindQuestion CommentKind = "question"
	KindNit      CommentKind = "nit"
	KindNote     CommentKind = "note"
)

type Side string

const (
	SideHead Side = "head"
	SideBase Side = "base"
)

type FindingState string

const (
	FindingKept      FindingState = "kept"
	FindingDismissed FindingState = "dismissed"
)

// ReviewState is everything a reviewer did in one review.
type ReviewState struct {
	// Seen holds the ids of hunks the reviewer has seen.
	Seen map[string]bool `json:"seen,omitempty"`
	// Positions is where each path was left, by path id.
	Positions map[string]Position `json:"positions,omitempty"`
	// Place is the line the reviewer was last on.
	Place    Place     `json:"place,omitzero"`
	Comments []Comment `json:"comments,omitempty"`
	Verdict  Verdict   `json:"verdict,omitempty"`
	// Body is the review's overall comment.
	Body string `json:"body,omitempty"`
	// Note is the reviewer's own note on why they are reviewing this.
	Note string `json:"note,omitempty"`
	// Notes are the reviewer's own notes on lines (ADR 0027).
	Notes []Note `json:"notes,omitempty"`
	// ReviewedHead is the head commit the reviewer last sent a review at.
	ReviewedHead string `json:"reviewedHead,omitempty"`
	// LastHead is the head commit the reviewer last had open.
	LastHead string `json:"lastHead,omitempty"`
	// Opened is when the reviewer last opened it.
	Opened time.Time `json:"opened,omitzero"`
	// Findings is what the reviewer did with each AI finding, by its id.
	Findings map[string]FindingState `json:"findings,omitempty"`
	// AI is the agent's last answer about the review (ADR 0020).
	AI *AIAnswer `json:"ai,omitempty"`
	// Read is, for each thread of a discussion, the last comment the
	// reviewer has read (ADR 0026).
	Read map[string]string `json:"read,omitempty"`
}

// AIAnswer is what the agent said about a review at one head.
type AIAnswer struct {
	Head     string    `json:"head"`
	Model    string    `json:"model,omitempty"`
	Thinking string    `json:"thinking,omitempty"`
	Overview string    `json:"overview,omitempty"`
	Findings []Finding `json:"findings,omitempty"`
	Asked    []Asked   `json:"asked,omitempty"`
}

// Finding is something the agent thinks is worth a look. It is never a
// comment until the reviewer makes it one.
type Finding struct {
	ID       string      `json:"id"`
	Severity CommentKind `json:"severity"`
	Path     string      `json:"path"`
	Line     int         `json:"line,omitempty"`
	EndLine  int         `json:"endLine,omitempty"`
	Function string      `json:"function,omitempty"`
	Text     string      `json:"text"`
	// Checked is what the agent did to be sure of it.
	Checked string `json:"checked,omitempty"`
	// Thread is the thread Text would reply to.
	Thread string `json:"thread,omitempty"`
	// Anchor is the text of its last line, as in Comment.
	Anchor string `json:"anchor,omitempty"`
	// Suggested says the agent of a session wrote it, in the words of a
	// comment (ADR 0043).
	Suggested bool `json:"suggested,omitempty"`
}

// Asked is a question to the agent and its answer.
type Asked struct {
	Context  string `json:"context,omitempty"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
	// The rest is of one asked in a chat (ADR 0044), whose answer comes later.
	ID   string  `json:"id,omitempty"`
	Kind AskKind `json:"kind,omitempty"`
	// Path and the lines are where it was asked, and Thread on which thread.
	Path    string `json:"path,omitempty"`
	Side    Side   `json:"side,omitempty"`
	Line    int    `json:"line,omitempty"`
	EndLine int    `json:"endLine,omitempty"`
	// Anchor is the text of its last line, as in Comment.
	Anchor string    `json:"anchor,omitempty"`
	Thread string    `json:"thread,omitempty"`
	At     time.Time `json:"at,omitzero"`
	// Failed says the agent stopped without an answer.
	Failed bool `json:"failed,omitempty"`
	// Deeper says the reviewer went on with it in the chat.
	Deeper bool `json:"deeper,omitempty"`
}

// AskKind is what a reviewer wants of the agent.
type AskKind string

const (
	AskQuestion AskKind = ""
	AskReview   AskKind = "review"
	AskNote     AskKind = "note"
	AskFix      AskKind = "fix"
	// AskComments hands over the comments on a folder's changes.
	AskComments AskKind = "comments"
	// AskDraw draws a path on a canvas of the chat.
	AskDraw AskKind = "draw"
)

type Position struct {
	Step int    `json:"step"`
	Path string `json:"path,omitempty"`
	Line int    `json:"line,omitempty"`
}

// Place is a line of a change: in the function Node, or of the whole File.
type Place struct {
	Node string `json:"node,omitempty"`
	File string `json:"file"`
	Side Side   `json:"side"`
	Line int    `json:"line"`
}

// Comment is one the reviewer wrote. Anchor is the text of its line, so it
// finds its line again after new commits move it.
type Comment struct {
	ID      string      `json:"id"`
	Path    string      `json:"path"`
	Side    Side        `json:"side"`
	Line    int         `json:"line"`
	EndLine int         `json:"endLine,omitempty"`
	Anchor  string      `json:"anchor,omitempty"`
	Kind    CommentKind `json:"kind"`
	Body    string      `json:"body"`
	// Replaces are the lines a code suggestion in Body was written for, as
	// they were.
	Replaces []string `json:"replaces,omitempty"`
	// ReplyTo is the review thread a reply answers.
	ReplyTo string `json:"replyTo,omitempty"`
	// Finding is the AI finding the comment was kept from.
	Finding string `json:"finding,omitempty"`
	// Suggested says an agent wrote it and the reviewer didn't edit or keep it
	// yet.
	Suggested bool `json:"suggested,omitempty"`
	// Unselected leaves a comment out of the next send.
	Unselected bool      `json:"unselected,omitempty"`
	Sent       bool      `json:"sent,omitempty"`
	Created    time.Time `json:"created"`
}

// Note is one the reviewer wrote on a line for themselves. It is not a kind
// of Comment, so nothing that sends comments can send it (ADR 0027). Anchor
// is the text of its last line.
type Note struct {
	ID      string    `json:"id"`
	Path    string    `json:"path"`
	Side    Side      `json:"side"`
	Line    int       `json:"line"`
	EndLine int       `json:"endLine,omitempty"`
	Anchor  string    `json:"anchor,omitempty"`
	Body    string    `json:"body"`
	Created time.Time `json:"created"`
}

// ReviewState returns the state saved under key, or an empty one.
func (s *Store) ReviewState(ctx context.Context, key Key) (ReviewState, error) {
	return readReviewState(ctx, s.db, key)
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func readReviewState(ctx context.Context, db querier, key Key) (ReviewState, error) {
	var data string
	err := db.QueryRowContext(ctx, "SELECT data FROM review_state WHERE key = ?", string(key)).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return ReviewState{}, nil
	}
	if err != nil {
		return ReviewState{}, fmt.Errorf("reading review state: %w", err)
	}
	var st ReviewState
	if err := json.Unmarshal([]byte(data), &st); err != nil {
		return ReviewState{}, fmt.Errorf("decoding review state: %w", err)
	}
	return st, nil
}

// ChangeReviewState has change make the next state from the one saved under
// key, and saves it, with no other save in between. It returns what it saved.
func (s *Store) ChangeReviewState(ctx context.Context, key Key, change func(ReviewState) ReviewState) (ReviewState, error) {
	var next ReviewState
	err := s.write(ctx, func(tx *sql.Tx) error {
		// SQLite refuses to turn a read into a write once another program has
		// written, so the write comes first.
		if _, err := tx.ExecContext(ctx, "UPDATE version SET value = value WHERE id = 1"); err != nil {
			return fmt.Errorf("saving review state: %w", err)
		}
		state, err := readReviewState(ctx, tx, key)
		if err != nil {
			return err
		}
		next = change(state)
		data, err := encode(next)
		if err != nil {
			return fmt.Errorf("saving review state: %w", err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO review_state (key, data, updated_at) VALUES (?, ?, ?)
			ON CONFLICT (key) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at`,
			string(key), data, now())
		if err != nil {
			return fmt.Errorf("saving review state: %w", err)
		}
		return nil
	})
	if err != nil {
		return ReviewState{}, err
	}
	return next, nil
}

// SaveReviewState replaces the state saved under key.
func (s *Store) SaveReviewState(ctx context.Context, key Key, st ReviewState) error {
	_, err := s.ChangeReviewState(ctx, key, func(ReviewState) ReviewState { return st })
	return err
}
