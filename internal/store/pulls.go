package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Section is where a pull request sits in the inbox.
type Section string

const (
	SectionWaiting   Section = "waiting"
	SectionRequested Section = "requested"
	SectionYours     Section = "yours"
	SectionWatching  Section = "watching"
	SectionDone      Section = "done"
)

// Sections in the order the inbox shows them.
var Sections = []Section{SectionWaiting, SectionRequested, SectionYours, SectionWatching, SectionDone}

type Kind string

const (
	KindPull       Kind = "pull"
	KindDiscussion Kind = "discussion"
)

// IsDiscussion reports whether p is a discussion rather than a pull request.
func (p Pull) IsDiscussion() bool {
	return p.Kind == KindDiscussion
}

// Pull is one open pull request as trail watch last read it, with where the
// inbox rules put it and why.
type Pull struct {
	// Kind is a pull request or a discussion (ADR 0026); rows written before
	// discussions have none and are pull requests.
	Kind   Kind   `json:"kind,omitempty"`
	Host   string `json:"host"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	Author string `json:"author"`
	URL    string `json:"url"`
	Body   string `json:"body,omitempty"`
	// BaseRef and HeadRef are branch names; BaseSHA and HeadSHA are the
	// commits GitHub compares.
	BaseRef   string    `json:"baseRef"`
	HeadRef   string    `json:"headRef"`
	BaseSHA   string    `json:"baseSha,omitempty"`
	HeadSHA   string    `json:"headSha"`
	Draft     bool      `json:"draft,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	// QuietAt is when GitHub says it was updated, when UpdatedAt leaves out a
	// push that changed nothing of the pull request (ADR 0043).
	QuietAt time.Time `json:"quietAt,omitzero"`
	// RequestedBy is who asked for the reviewer's review, when someone did.
	RequestedBy string `json:"requestedBy,omitempty"`
	// Checks is the head commit's combined state: success, failure,
	// pending, or empty when it has none.
	Checks    string   `json:"checks,omitempty"`
	Failing   []Check  `json:"failing,omitempty"`
	Approvals int      `json:"approvals,omitempty"`
	Issues    []string `json:"issues,omitempty"`
	// Threads are the review threads the reviewer took part in.
	Threads []Thread `json:"threads,omitempty"`
	// Commits since the reviewer's last review, newest first.
	Since []Commit `json:"since,omitempty"`

	// Category, Locked and Latest are a discussion's: its category, whether
	// it takes comments, and its newest comment, which opening it marks seen.
	Category string `json:"category,omitempty"`
	Locked   bool   `json:"locked,omitempty"`
	Latest   string `json:"latest,omitempty"`

	Section Section `json:"section"`
	// Badge is the short mark the inbox shows, such as "2 replies".
	Badge string `json:"badge,omitempty"`
	// Reason is the line under the title saying why it's there.
	Reason string `json:"reason,omitempty"`

	Done     bool   `json:"-"`
	Muted    bool   `json:"-"`
	SeenHead string `json:"-"`
	// Size is what the reviewer last asked trail to measure; nil until then.
	Size *Size `json:"-"`
}

// Size is how big a pull request's review is at one head.
type Size struct {
	Head     string `json:"head"`
	Paths    int    `json:"paths"`
	Changes  int    `json:"changes"`
	Untested int    `json:"untested"`
}

type Thread struct {
	ID       string    `json:"id"`
	Path     string    `json:"path"`
	Line     int       `json:"line,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	Resolved bool      `json:"resolved,omitempty"`
	Outdated bool      `json:"outdated,omitempty"`
	LastBy   string    `json:"lastBy"`
	LastAt   time.Time `json:"lastAt"`
	// Answered is true when someone else wrote after the reviewer.
	Answered bool   `json:"answered,omitempty"`
	First    string `json:"first,omitempty"`
}

type Commit struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
}

type Check struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// PutPulls replaces what the store holds for one repository with pulls: new
// ones are added, read ones updated, and those no longer open removed. What
// the reviewer set (done, muted, seen) is kept.
func (s *Store) PutPulls(ctx context.Context, host, repo string, pulls []Pull) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		keep := make([]int, 0, len(pulls))
		for _, p := range pulls {
			p.Host, p.Repo = host, repo
			data, err := encode(p)
			if err != nil {
				return fmt.Errorf("saving a pull request: %w", err)
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO pulls (host, repo, number, data, section, updated_at)
				VALUES (?, ?, ?, ?, ?, ?)
				ON CONFLICT (host, repo, number) DO UPDATE SET
					data = excluded.data, section = excluded.section, updated_at = excluded.updated_at`,
				host, repo, p.Number, data, string(p.Section), p.UpdatedAt.UnixMilli())
			if err != nil {
				return fmt.Errorf("saving a pull request: %w", err)
			}
			keep = append(keep, p.Number)
		}
		open, err := json.Marshal(keep)
		if err != nil {
			return fmt.Errorf("listing open pull requests: %w", err)
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM pulls WHERE host = ? AND repo = ?
			AND number NOT IN (SELECT value FROM json_each(?))`, host, repo, string(open))
		if err != nil {
			return fmt.Errorf("removing closed pull requests: %w", err)
		}
		return nil
	})
}

// Pulls returns every pull request in the store. One marked done shows as
// done until it changes again.
func (s *Store) Pulls(ctx context.Context) ([]Pull, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT data, done, muted, seen_head, size, updated_at FROM pulls")
	if err != nil {
		return nil, fmt.Errorf("reading pull requests: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var pulls []Pull
	for rows.Next() {
		var data, seen, size string
		var done, updated int64
		var muted bool
		if err := rows.Scan(&data, &done, &muted, &seen, &size, &updated); err != nil {
			return nil, fmt.Errorf("reading pull requests: %w", err)
		}
		var p Pull
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return nil, fmt.Errorf("decoding a pull request: %w", err)
		}
		p.Done = done != 0 && done >= max(updated, 1)
		p.Muted = muted
		p.SeenHead = seen
		if size != "" {
			var sz Size
			if err := json.Unmarshal([]byte(size), &sz); err != nil {
				return nil, fmt.Errorf("decoding a pull request's size: %w", err)
			}
			p.Size = &sz
		}
		pulls = append(pulls, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading pull requests: %w", err)
	}
	slices.SortFunc(pulls, func(a, b Pull) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return pulls, nil
}

// Pull returns one pull request.
func (s *Store) Pull(ctx context.Context, host, repo string, number int) (Pull, error) {
	pulls, err := s.Pulls(ctx)
	if err != nil {
		return Pull{}, err
	}
	for _, p := range pulls {
		if p.Host == host && p.Repo == repo && p.Number == number {
			return p, nil
		}
	}
	return Pull{}, ErrNotFound
}

// MarkDone takes a pull request out of the inbox until it changes again.
func (s *Store) MarkDone(ctx context.Context, host, repo string, number int, done bool) error {
	return s.update(ctx, "UPDATE pulls SET done = CASE WHEN ? THEN max(updated_at, 1) ELSE 0 END WHERE host = ? AND repo = ? AND number = ?",
		done, host, repo, number)
}

// Mute keeps a pull request in watching, without notifications.
func (s *Store) Mute(ctx context.Context, host, repo string, number int, muted bool) error {
	return s.update(ctx, "UPDATE pulls SET muted = ? WHERE host = ? AND repo = ? AND number = ?", muted, host, repo, number)
}

// MarkSeen records the head the reviewer last looked at.
func (s *Store) MarkSeen(ctx context.Context, host, repo string, number int, head string) error {
	return s.update(ctx, "UPDATE pulls SET seen_head = ? WHERE host = ? AND repo = ? AND number = ?", head, host, repo, number)
}

// SetSize records how big a pull request's review is. A poll keeps it; the
// inbox shows it as older once the head moves on.
func (s *Store) SetSize(ctx context.Context, host, repo string, number int, size Size) error {
	data, err := json.Marshal(size)
	if err != nil {
		return fmt.Errorf("encoding a pull request's size: %w", err)
	}
	return s.update(ctx, "UPDATE pulls SET size = ? WHERE host = ? AND repo = ? AND number = ?", string(data), host, repo, number)
}

// update runs one UPDATE of a single pull request.
func (s *Store) update(ctx context.Context, query string, args ...any) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("updating a pull request: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("updating a pull request: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// Poll is how the last poll of a host went.
type Poll struct {
	Host string
	At   time.Time
	// Error is the reason the last poll failed, or empty.
	Error string
	// Remaining is the host's API calls left this hour, or -1 if unknown.
	Remaining int
}

func (s *Store) RecordPoll(ctx context.Context, p Poll) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO polls (host, at, error, remaining) VALUES (?, ?, ?, ?)
			ON CONFLICT (host) DO UPDATE SET at = excluded.at, error = excluded.error, remaining = excluded.remaining`,
			p.Host, p.At.UnixMilli(), p.Error, p.Remaining)
		if err != nil {
			return fmt.Errorf("recording a poll: %w", err)
		}
		return nil
	})
}

// RepoName is a repository on a host.
type RepoName struct{ Host, Repo string }

// ForgetPulls drops the pull requests of every repository not in keep, such as
// one taken out of the config.
func (s *Store) ForgetPulls(ctx context.Context, keep []RepoName) error {
	pulls, err := s.Pulls(ctx)
	if err != nil {
		return err
	}
	gone := map[RepoName]bool{}
	for _, p := range pulls {
		if name := (RepoName{p.Host, p.Repo}); !slices.Contains(keep, name) {
			gone[name] = true
		}
	}
	if len(gone) == 0 {
		return nil
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		for name := range gone {
			if _, err := tx.ExecContext(ctx, "DELETE FROM pulls WHERE host = ? AND repo = ?", name.Host, name.Repo); err != nil {
				return fmt.Errorf("forgetting a repository's pull requests: %w", err)
			}
		}
		return nil
	})
}

// ForgetPolls drops the last poll of every host not in keep, such as one
// taken out of the config.
func (s *Store) ForgetPolls(ctx context.Context, keep []string) error {
	rows, err := s.db.QueryContext(ctx, "SELECT host FROM polls")
	if err != nil {
		return fmt.Errorf("reading polls: %w", err)
	}
	var gone []string
	for rows.Next() {
		var host string
		if err := rows.Scan(&host); err != nil {
			return errors.Join(fmt.Errorf("reading polls: %w", err), rows.Close())
		}
		if !slices.Contains(keep, host) {
			gone = append(gone, host)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("reading polls: %w", err)
	}
	if len(gone) == 0 {
		return nil
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		for _, host := range gone {
			if _, err := tx.ExecContext(ctx, "DELETE FROM polls WHERE host = ?", host); err != nil {
				return fmt.Errorf("forgetting a poll: %w", err)
			}
		}
		return nil
	})
}

func (s *Store) Polls(ctx context.Context) ([]Poll, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT host, at, error, remaining FROM polls ORDER BY host")
	if err != nil {
		return nil, fmt.Errorf("reading polls: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var polls []Poll
	for rows.Next() {
		var p Poll
		var at int64
		if err := rows.Scan(&p.Host, &at, &p.Error, &p.Remaining); err != nil {
			return nil, fmt.Errorf("reading polls: %w", err)
		}
		p.At = time.UnixMilli(at)
		polls = append(polls, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading polls: %w", err)
	}
	return polls, nil
}
