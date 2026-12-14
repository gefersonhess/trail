package forge

import (
	"context"
	"fmt"
	"net/http"
)

type Event string

const (
	// EventPending leaves the review as a draft on GitHub.
	EventPending        Event = ""
	EventComment        Event = "COMMENT"
	EventApprove        Event = "APPROVE"
	EventRequestChanges Event = "REQUEST_CHANGES"
)

type Side string

const (
	SideRight Side = "RIGHT"
	SideLeft  Side = "LEFT"
)

// NewReview is one review to submit: an overall body, a verdict, and inline
// comments on lines of GitHub's diff at Commit.
type NewReview struct {
	Commit   string
	Body     string
	Event    Event
	Comments []NewComment
}

type NewComment struct {
	Path string
	Side Side
	Line int
	// StartLine, when set, makes the comment cover StartLine to Line.
	StartLine int
	Body      string
}

// SubmitReview submits a review and returns its URL.
func (c *Client) SubmitReview(ctx context.Context, repo string, number int, r NewReview) (string, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return "", err
	}
	type wireComment struct {
		Path      string `json:"path"`
		Side      Side   `json:"side"`
		Line      int    `json:"line"`
		StartLine int    `json:"start_line,omitempty"`
		StartSide Side   `json:"start_side,omitempty"`
		Body      string `json:"body"`
	}
	body := map[string]any{"commit_id": r.Commit, "body": r.Body}
	if r.Event != EventPending {
		body["event"] = r.Event
	}
	comments := make([]wireComment, 0, len(r.Comments))
	for _, c := range r.Comments {
		w := wireComment{Path: c.Path, Side: c.Side, Line: c.Line, Body: c.Body}
		if c.StartLine != 0 && c.StartLine != c.Line {
			w.StartLine, w.StartSide = c.StartLine, c.Side
		}
		comments = append(comments, w)
	}
	body["comments"] = comments
	var out struct {
		URL string `json:"html_url"`
	}
	url := fmt.Sprintf("%s/repos/%s/%s/pulls/%d/reviews", c.endpoints.REST, owner, name, number)
	if _, err := c.do(ctx, http.MethodPost, url, body, &out); err != nil {
		return "", fmt.Errorf("submitting the review: %w", err)
	}
	return out.URL, nil
}

// Reply answers a review thread through the id of any of its comments.
func (c *Client) Reply(ctx context.Context, repo string, number int, commentID int64, text string) error {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("%s/repos/%s/%s/pulls/%d/comments/%d/replies", c.endpoints.REST, owner, name, number, commentID)
	if _, err := c.do(ctx, http.MethodPost, url, map[string]string{"body": text}, nil); err != nil {
		return fmt.Errorf("replying: %w", err)
	}
	return nil
}

// PostComment posts one comment on a line at once, outside a review.
func (c *Client) PostComment(ctx context.Context, repo string, number int, commit string, comment NewComment) error {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return err
	}
	body := map[string]any{"commit_id": commit, "path": comment.Path, "side": comment.Side, "line": comment.Line, "body": comment.Body}
	if comment.StartLine != 0 && comment.StartLine != comment.Line {
		body["start_line"], body["start_side"] = comment.StartLine, comment.Side
	}
	url := fmt.Sprintf("%s/repos/%s/%s/pulls/%d/comments", c.endpoints.REST, owner, name, number)
	if _, err := c.do(ctx, http.MethodPost, url, body, nil); err != nil {
		return fmt.Errorf("posting the comment: %w", err)
	}
	return nil
}

// Resolve resolves a review thread, or reopens it.
func (c *Client) Resolve(ctx context.Context, threadID string, resolved bool) error {
	mutation := `mutation($id: ID!) { resolveReviewThread(input: {threadId: $id}) { thread { id } } }`
	if !resolved {
		mutation = `mutation($id: ID!) { unresolveReviewThread(input: {threadId: $id}) { thread { id } } }`
	}
	var out map[string]any
	if _, err := c.graphql(ctx, mutation, map[string]any{"id": threadID}, &out); err != nil {
		return fmt.Errorf("resolving the thread: %w", err)
	}
	return nil
}
