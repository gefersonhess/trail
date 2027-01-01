package forge

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrDiscussionsOff says a repository has GitHub Discussions turned off, so
// a poll has nothing to read until someone turns them on (ADR 0026).
var ErrDiscussionsOff = errors.New("the repository has discussions turned off")

const (
	// maxDiscussions is one poll's page, newest first. A poll every few
	// minutes never sees this many change, and trail watch stops reading at
	// the first one it already has.
	maxDiscussions = 50
	// pageSize is GitHub's largest page, for a discussion's comments and
	// for one comment's replies.
	pageSize = 100
)

// DiscussionSummary is what a poll reads of a discussion: enough to put it
// in the inbox and to tell whether it changed since the last poll.
type DiscussionSummary struct {
	Number    int
	Title     string
	URL       string
	Author    string
	Category  string
	Labels    []string
	Closed    bool
	Locked    bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Discussions is one repository's discussions, most recently updated first,
// and who the token belongs to.
type Discussions struct {
	Viewer      string
	Discussions []DiscussionSummary
	Budget      Budget
}

// Discussion is one discussion in full. Each top-level comment and its
// replies is a Thread with no path; GitHub nests replies one level deep.
type Discussion struct {
	ID         string
	Number     int
	Title      string
	Body       string
	URL        string
	Author     string
	Category   string
	Labels     []string
	Closed     bool
	Locked     bool
	Answerable bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
	Threads    []Thread
}

const discussionsQuery = `query($owner: String!, $name: String!, $first: Int!) {
	viewer { login }
	rateLimit { remaining resetAt }
	repository(owner: $owner, name: $name) {
		hasDiscussionsEnabled
		discussions(first: $first, orderBy: {field: UPDATED_AT, direction: DESC}) { nodes {
			number title url closed locked createdAt updatedAt
			author { login }
			category { name }
			labels(first: 20) { nodes { name } }
		} }
	}
}`

const commentFields = `id databaseId url body createdAt lastEditedAt isMinimized deletedAt author { login }`

var (
	discussionQuery = `query($owner: String!, $name: String!, $number: Int!, $after: String) {
	viewer { login }
	repository(owner: $owner, name: $name) {
		discussion(number: $number) {
			id number title body url closed locked createdAt updatedAt
			author { login }
			category { name isAnswerable }
			labels(first: 20) { nodes { name } }
			comments(first: ` + fmt.Sprint(pageSize) + `, after: $after) {
				pageInfo { hasNextPage endCursor }
				nodes {
					` + commentFields + ` isAnswer viewerCanMarkAsAnswer viewerCanUnmarkAsAnswer
					replies(first: ` + fmt.Sprint(pageSize) + `) {
						pageInfo { hasNextPage endCursor }
						nodes { ` + commentFields + ` }
					}
				}
			}
		}
	}
}`

	repliesQuery = `query($id: ID!, $after: String) {
	node(id: $id) { ... on DiscussionComment {
		replies(first: ` + fmt.Sprint(pageSize) + `, after: $after) {
			pageInfo { hasNextPage endCursor }
			nodes { ` + commentFields + ` }
		}
	} }
}`
)

const addDiscussionComment = `mutation($discussion: ID!, $body: String!, $replyTo: ID) {
	addDiscussionComment(input: {discussionId: $discussion, body: $body, replyToId: $replyTo}) {
		comment { url }
	}
}`

const (
	markAnswer = `mutation($id: ID!) {
	markDiscussionCommentAsAnswer(input: {id: $id}) { clientMutationId }
}`
	unmarkAnswer = `mutation($id: ID!) {
	unmarkDiscussionCommentAsAnswer(input: {id: $id}) { clientMutationId }
}`
)

type wirePage struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

type wireDiscussionComment struct {
	ID           string     `json:"id"`
	DatabaseID   int64      `json:"databaseId"`
	URL          string     `json:"url"`
	Body         string     `json:"body"`
	CreatedAt    time.Time  `json:"createdAt"`
	LastEditedAt *time.Time `json:"lastEditedAt"`
	IsMinimized  bool       `json:"isMinimized"`
	DeletedAt    *time.Time `json:"deletedAt"`
	Author       *login     `json:"author"`
}

func (w wireDiscussionComment) comment() Comment {
	return Comment{
		ID: w.DatabaseID, NodeID: w.ID, URL: w.URL, Author: w.Author.name(), Body: lf(w.Body), CreatedAt: w.CreatedAt,
		Edited: w.LastEditedAt != nil, Minimized: w.IsMinimized, Deleted: w.DeletedAt != nil,
	}
}

type wireReplies struct {
	PageInfo wirePage                `json:"pageInfo"`
	Nodes    []wireDiscussionComment `json:"nodes"`
}

type wireLabels struct {
	Nodes []struct {
		Name string `json:"name"`
	} `json:"nodes"`
}

func (l wireLabels) names() []string {
	var out []string
	for _, n := range l.Nodes {
		out = append(out, n.Name)
	}
	return out
}

// Discussions reads a repository's discussions, most recently updated
// first. It answers ErrDiscussionsOff when the repository has none to read.
func (c *Client) Discussions(ctx context.Context, repo string) (Discussions, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return Discussions{}, err
	}
	var resp struct {
		wireHeader
		Repository *struct {
			Enabled     bool `json:"hasDiscussionsEnabled"`
			Discussions *struct {
				Nodes []struct {
					Number    int       `json:"number"`
					Title     string    `json:"title"`
					URL       string    `json:"url"`
					Closed    bool      `json:"closed"`
					Locked    bool      `json:"locked"`
					CreatedAt time.Time `json:"createdAt"`
					UpdatedAt time.Time `json:"updatedAt"`
					Author    *login    `json:"author"`
					Category  struct {
						Name string `json:"name"`
					} `json:"category"`
					Labels wireLabels `json:"labels"`
				} `json:"nodes"`
			} `json:"discussions"`
		} `json:"repository"`
	}
	vars := map[string]any{"owner": owner, "name": name, "first": maxDiscussions}
	if _, err := c.graphql(ctx, discussionsQuery, vars, &resp); err != nil {
		return Discussions{}, fmt.Errorf("reading %s's discussions: %w", repo, err)
	}
	if resp.Repository == nil {
		return Discussions{}, fmt.Errorf("reading %s's discussions: %w", repo, ErrNotFound)
	}
	if !resp.Repository.Enabled || resp.Repository.Discussions == nil {
		return Discussions{}, fmt.Errorf("reading %s's discussions: %w", repo, ErrDiscussionsOff)
	}
	out := Discussions{Viewer: resp.Viewer.Login, Budget: Budget{Remaining: resp.RateLimit.Remaining, Reset: resp.RateLimit.ResetAt}}
	for _, d := range resp.Repository.Discussions.Nodes {
		out.Discussions = append(out.Discussions, DiscussionSummary{
			Number: d.Number, Title: d.Title, URL: d.URL, Author: d.Author.name(), Category: d.Category.Name,
			Labels: d.Labels.names(), Closed: d.Closed, Locked: d.Locked, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
		})
	}
	return out, nil
}

// Discussion reads one discussion with every comment and reply, page by
// page, and who the token belongs to.
func (c *Client) Discussion(ctx context.Context, repo string, number int) (Discussion, string, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return Discussion{}, "", err
	}
	var (
		d      Discussion
		viewer string
		after  any
	)
	for {
		var resp struct {
			Viewer     login `json:"viewer"`
			Repository *struct {
				Discussion *struct {
					ID        string    `json:"id"`
					Number    int       `json:"number"`
					Title     string    `json:"title"`
					Body      string    `json:"body"`
					URL       string    `json:"url"`
					Closed    bool      `json:"closed"`
					Locked    bool      `json:"locked"`
					CreatedAt time.Time `json:"createdAt"`
					UpdatedAt time.Time `json:"updatedAt"`
					Author    *login    `json:"author"`
					Category  struct {
						Name         string `json:"name"`
						IsAnswerable bool   `json:"isAnswerable"`
					} `json:"category"`
					Labels   wireLabels `json:"labels"`
					Comments struct {
						PageInfo wirePage `json:"pageInfo"`
						Nodes    []struct {
							wireDiscussionComment
							IsAnswer  bool        `json:"isAnswer"`
							CanMark   bool        `json:"viewerCanMarkAsAnswer"`
							CanUnmark bool        `json:"viewerCanUnmarkAsAnswer"`
							Replies   wireReplies `json:"replies"`
						} `json:"nodes"`
					} `json:"comments"`
				} `json:"discussion"`
			} `json:"repository"`
		}
		vars := map[string]any{"owner": owner, "name": name, "number": number, "after": after}
		if _, err := c.graphql(ctx, discussionQuery, vars, &resp); err != nil {
			return Discussion{}, "", fmt.Errorf("reading %s discussion #%d: %w", repo, number, err)
		}
		if resp.Repository == nil || resp.Repository.Discussion == nil {
			return Discussion{}, "", fmt.Errorf("reading %s discussion #%d: %w", repo, number, ErrNotFound)
		}
		w := resp.Repository.Discussion
		viewer = resp.Viewer.Login
		if d.ID == "" {
			d = Discussion{
				ID: w.ID, Number: w.Number, Title: w.Title, Body: lf(w.Body), URL: w.URL, Author: w.Author.name(),
				Category: w.Category.Name, Labels: w.Labels.names(), Closed: w.Closed, Locked: w.Locked,
				Answerable: w.Category.IsAnswerable, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
			}
		}
		for _, n := range w.Comments.Nodes {
			t := Thread{ID: n.ID, Answer: n.IsAnswer, CanAnswer: n.CanMark || n.CanUnmark, Comments: []Comment{n.comment()}}
			replies := n.Replies
			for {
				for _, r := range replies.Nodes {
					t.Comments = append(t.Comments, r.comment())
				}
				if !replies.PageInfo.HasNextPage {
					break
				}
				if replies, err = c.replies(ctx, n.ID, replies.PageInfo.EndCursor); err != nil {
					return Discussion{}, "", fmt.Errorf("reading %s discussion #%d: %w", repo, number, err)
				}
			}
			d.Threads = append(d.Threads, t)
		}
		if !w.Comments.PageInfo.HasNextPage {
			return d, viewer, nil
		}
		after = w.Comments.PageInfo.EndCursor
	}
}

func (c *Client) replies(ctx context.Context, commentID, after string) (wireReplies, error) {
	var resp struct {
		Node *struct {
			Replies wireReplies `json:"replies"`
		} `json:"node"`
	}
	if _, err := c.graphql(ctx, repliesQuery, map[string]any{"id": commentID, "after": after}, &resp); err != nil {
		return wireReplies{}, fmt.Errorf("reading a comment's replies: %w", err)
	}
	if resp.Node == nil {
		return wireReplies{}, fmt.Errorf("reading a comment's replies: %w", ErrNotFound)
	}
	return resp.Node.Replies, nil
}

// AddDiscussionComment posts body on a discussion, as a reply to the
// top-level comment replyTo when it is set, and returns its URL.
func (c *Client) AddDiscussionComment(ctx context.Context, discussionID, replyTo, body string) (string, error) {
	vars := map[string]any{"discussion": discussionID, "body": body, "replyTo": nil}
	if replyTo != "" {
		vars["replyTo"] = replyTo
	}
	var resp struct {
		Add *struct {
			Comment struct {
				URL string `json:"url"`
			} `json:"comment"`
		} `json:"addDiscussionComment"`
	}
	if _, err := c.graphql(ctx, addDiscussionComment, vars, &resp); err != nil {
		return "", fmt.Errorf("posting the discussion comment: %w", err)
	}
	if resp.Add == nil {
		return "", errors.New("posting the discussion comment: GitHub answered without the comment")
	}
	return resp.Add.Comment.URL, nil
}

// MarkAnswer makes the top-level comment commentID the answer of its
// discussion, or no longer.
func (c *Client) MarkAnswer(ctx context.Context, commentID string, answer bool) error {
	query, what := markAnswer, "marking the answer"
	if !answer {
		query, what = unmarkAnswer, "unmarking the answer"
	}
	if _, err := c.graphql(ctx, query, map[string]any{"id": commentID}, &struct{}{}); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}
