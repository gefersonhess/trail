package forge

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// The most a repository's read returns. Beyond these, the oldest are left
// out; a reviewer's inbox rarely has more than a few dozen pull requests per
// repository.
const (
	maxPulls    = 50
	maxThreads  = 100
	maxComments = 50
	maxReviews  = 50
	maxCommits  = 100
)

type PullRequest struct {
	Number  int
	Title   string
	Body    string
	URL     string
	Author  string
	BaseRef string
	HeadRef string
	BaseSHA string
	HeadSHA string
	Draft   bool
	// State is OPEN, CLOSED or MERGED.
	State     string
	Labels    []string
	CreatedAt time.Time
	UpdatedAt time.Time
	// Requested holds the logins of reviewers asked for and not yet heard
	// from; a team is "team:<slug>".
	Requested []string
	Reviews   []Review
	Threads   []Thread
	// Commits are the pull request's commits, oldest first.
	Commits []Commit
	// Checks is the head commit's combined state: SUCCESS, FAILURE,
	// PENDING, ERROR or EXPECTED, or empty when it has none.
	Checks        string
	FailingChecks []Check
	Issues        []int
	// Events are when reviews were requested, and by whom, oldest first.
	Events []RequestEvent
}

type Check struct {
	Name  string
	State string
	URL   string
}

type Review struct {
	Author      string
	State       string
	Commit      string
	SubmittedAt time.Time
}

type Thread struct {
	ID       string
	Path     string
	Line     int
	Resolved bool
	Outdated bool
	// Answer marks a discussion thread whose first comment is the accepted
	// answer of a Q&A discussion.
	Answer bool
	// CanAnswer says the reviewer may make it the answer, or no longer.
	CanAnswer bool
	Comments  []Comment
}

type Comment struct {
	// ID is the comment's REST id, which a reply names.
	ID int64
	// URL is the comment's own page on GitHub, which a link to it copies.
	URL string
	// NodeID is the comment's GraphQL id, which a discussion reply names.
	NodeID    string
	Author    string
	Body      string
	CreatedAt time.Time
	// Edited, Minimized and Deleted are what GitHub says of a discussion
	// comment; a deleted one stays so its replies keep their parent.
	Edited    bool
	Minimized bool
	Deleted   bool
}

type Commit struct {
	SHA     string
	Subject string
}

type RequestEvent struct {
	Actor     string
	Reviewer  string
	CreatedAt time.Time
}

const pullFields = `
	number title body url isDraft state createdAt updatedAt
	author { login }
	labels(first: 20) { nodes { name } }
	baseRefName headRefName baseRefOid headRefOid
	reviewRequests(first: 20) { nodes { requestedReviewer { ... on User { login } ... on Team { slug } } } }
	reviews(last: %[3]d) { nodes { author { login } state submittedAt commit { oid } } }
	reviewThreads(first: %[1]d) { nodes {
		id isResolved isOutdated path line
		comments(first: %[2]d) { nodes { databaseId url author { login } body createdAt } }
	} }
	commits(last: %[4]d) { nodes { commit { oid messageHeadline } } }
	headCommit: commits(last: 1) { nodes { commit { statusCheckRollup {
		state
		contexts(first: 20) { nodes {
			... on CheckRun { name conclusion detailsUrl }
			... on StatusContext { context state targetUrl }
		} }
	} } } }
	closingIssuesReferences(first: 10) { nodes { number } }
	timelineItems(last: 20, itemTypes: [REVIEW_REQUESTED_EVENT]) { nodes {
		... on ReviewRequestedEvent { createdAt actor { login } requestedReviewer { ... on User { login } } }
	} }`

var (
	pullsQuery = fmt.Sprintf(`query($owner: String!, $name: String!) {
	viewer { login }
	rateLimit { remaining resetAt }
	repository(owner: $owner, name: $name) {
		pullRequests(states: OPEN, first: %d, orderBy: {field: UPDATED_AT, direction: DESC}) { nodes {`+pullFields+`
		} }
	}
}`, maxPulls, maxThreads, maxComments, maxReviews, maxCommits)

	pullQuery = fmt.Sprintf(`query($owner: String!, $name: String!, $number: Int!) {
	viewer { login }
	rateLimit { remaining resetAt }
	repository(owner: $owner, name: $name) {
		pullRequest(number: $number) {`+pullFields+`
		}
	}
}`, maxThreads, maxComments, maxReviews, maxCommits)
)

type wirePull struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	URL       string    `json:"url"`
	IsDraft   bool      `json:"isDraft"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Author    *login    `json:"author"`
	Labels    struct {
		Nodes []struct {
			Name string `json:"name"`
		} `json:"nodes"`
	} `json:"labels"`
	BaseRef  string `json:"baseRefName"`
	HeadRef  string `json:"headRefName"`
	BaseOid  string `json:"baseRefOid"`
	HeadOid  string `json:"headRefOid"`
	Requests struct {
		Nodes []struct {
			Reviewer *struct {
				Login string `json:"login"`
				Slug  string `json:"slug"`
			} `json:"requestedReviewer"`
		} `json:"nodes"`
	} `json:"reviewRequests"`
	Reviews struct {
		Nodes []struct {
			Author      *login    `json:"author"`
			State       string    `json:"state"`
			SubmittedAt time.Time `json:"submittedAt"`
			Commit      *struct {
				Oid string `json:"oid"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"reviews"`
	Threads struct {
		Nodes []struct {
			ID         string `json:"id"`
			IsResolved bool   `json:"isResolved"`
			IsOutdated bool   `json:"isOutdated"`
			Path       string `json:"path"`
			Line       *int   `json:"line"`
			Comments   struct {
				Nodes []struct {
					DatabaseID int64     `json:"databaseId"`
					URL        string    `json:"url"`
					Author     *login    `json:"author"`
					Body       string    `json:"body"`
					CreatedAt  time.Time `json:"createdAt"`
				} `json:"nodes"`
			} `json:"comments"`
		} `json:"nodes"`
	} `json:"reviewThreads"`
	Commits struct {
		Nodes []struct {
			Commit struct {
				Oid      string      `json:"oid"`
				Headline string      `json:"messageHeadline"`
				Rollup   *wireRollup `json:"statusCheckRollup"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
	HeadCommit struct {
		Nodes []struct {
			Commit struct {
				Rollup *wireRollup `json:"statusCheckRollup"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"headCommit"`
	Issues struct {
		Nodes []struct {
			Number int `json:"number"`
		} `json:"nodes"`
	} `json:"closingIssuesReferences"`
	Timeline struct {
		Nodes []struct {
			CreatedAt time.Time `json:"createdAt"`
			Actor     *login    `json:"actor"`
			Reviewer  *login    `json:"requestedReviewer"`
		} `json:"nodes"`
	} `json:"timelineItems"`
}

type login struct {
	Login string `json:"login"`
}

func (l *login) name() string {
	if l == nil {
		return "ghost"
	}
	return l.Login
}

type wireHeader struct {
	Viewer    login `json:"viewer"`
	RateLimit struct {
		Remaining int       `json:"remaining"`
		ResetAt   time.Time `json:"resetAt"`
	} `json:"rateLimit"`
}

// Read is one repository's open pull requests, and who the token belongs to.
type Read struct {
	Viewer string
	Pulls  []PullRequest
	Budget Budget
}

// Pulls reads a repository's open pull requests, most recently updated first.
func (c *Client) Pulls(ctx context.Context, repo string) (Read, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return Read{}, err
	}
	var resp struct {
		wireHeader
		Repository *struct {
			Pulls struct {
				Nodes []wirePull `json:"nodes"`
			} `json:"pullRequests"`
		} `json:"repository"`
	}
	if _, err := c.graphql(ctx, pullsQuery, map[string]any{"owner": owner, "name": name}, &resp); err != nil {
		return Read{}, fmt.Errorf("reading %s's pull requests: %w", repo, err)
	}
	if resp.Repository == nil {
		return Read{}, fmt.Errorf("reading %s's pull requests: %w", repo, ErrNotFound)
	}
	read := Read{Viewer: resp.Viewer.Login, Budget: Budget{Remaining: resp.RateLimit.Remaining, Reset: resp.RateLimit.ResetAt}}
	for _, w := range resp.Repository.Pulls.Nodes {
		read.Pulls = append(read.Pulls, w.pull())
	}
	return read, nil
}

// Pull reads one pull request, open or not.
func (c *Client) Pull(ctx context.Context, repo string, number int) (PullRequest, string, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return PullRequest{}, "", err
	}
	var resp struct {
		wireHeader
		Repository *struct {
			Pull *wirePull `json:"pullRequest"`
		} `json:"repository"`
	}
	vars := map[string]any{"owner": owner, "name": name, "number": number}
	if _, err := c.graphql(ctx, pullQuery, vars, &resp); err != nil {
		return PullRequest{}, "", fmt.Errorf("reading %s#%d: %w", repo, number, err)
	}
	if resp.Repository == nil || resp.Repository.Pull == nil {
		return PullRequest{}, "", fmt.Errorf("reading %s#%d: %w", repo, number, ErrNotFound)
	}
	return resp.Repository.Pull.pull(), resp.Viewer.Login, nil
}

func (w wirePull) pull() PullRequest {
	p := PullRequest{
		Number: w.Number, Title: w.Title, Body: lf(w.Body), URL: w.URL, Author: w.Author.name(),
		BaseRef: w.BaseRef, HeadRef: w.HeadRef, BaseSHA: w.BaseOid, HeadSHA: w.HeadOid,
		Draft: w.IsDraft, State: w.State, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}
	for _, l := range w.Labels.Nodes {
		p.Labels = append(p.Labels, l.Name)
	}
	for _, r := range w.Requests.Nodes {
		switch {
		case r.Reviewer == nil:
		case r.Reviewer.Login != "":
			p.Requested = append(p.Requested, r.Reviewer.Login)
		case r.Reviewer.Slug != "":
			p.Requested = append(p.Requested, "team:"+r.Reviewer.Slug)
		}
	}
	for _, r := range w.Reviews.Nodes {
		review := Review{Author: r.Author.name(), State: r.State, SubmittedAt: r.SubmittedAt}
		if r.Commit != nil {
			review.Commit = r.Commit.Oid
		}
		p.Reviews = append(p.Reviews, review)
	}
	for _, t := range w.Threads.Nodes {
		thread := Thread{ID: t.ID, Path: t.Path, Resolved: t.IsResolved, Outdated: t.IsOutdated}
		if t.Line != nil {
			thread.Line = *t.Line
		}
		for _, c := range t.Comments.Nodes {
			thread.Comments = append(thread.Comments, Comment{ID: c.DatabaseID, URL: c.URL, Author: c.Author.name(), Body: lf(c.Body), CreatedAt: c.CreatedAt})
		}
		p.Threads = append(p.Threads, thread)
	}
	for _, c := range w.Commits.Nodes {
		p.Commits = append(p.Commits, Commit{SHA: c.Commit.Oid, Subject: c.Commit.Headline})
	}
	rollup := w.headRollup()
	if rollup != nil {
		p.Checks = rollup.State
		p.FailingChecks = rollup.failing()
	}
	for _, i := range w.Issues.Nodes {
		p.Issues = append(p.Issues, i.Number)
	}
	for _, e := range w.Timeline.Nodes {
		if e.Reviewer == nil {
			continue
		}
		p.Events = append(p.Events, RequestEvent{Actor: e.Actor.name(), Reviewer: e.Reviewer.Login, CreatedAt: e.CreatedAt})
	}
	return p
}

type wireRollup struct {
	State    string `json:"state"`
	Contexts struct {
		Nodes []struct {
			Name       string `json:"name"`
			Conclusion string `json:"conclusion"`
			DetailsURL string `json:"detailsUrl"`
			Context    string `json:"context"`
			State      string `json:"state"`
			TargetURL  string `json:"targetUrl"`
		} `json:"nodes"`
	} `json:"contexts"`
}

func (w wirePull) headRollup() *wireRollup {
	if n := len(w.HeadCommit.Nodes); n > 0 && w.HeadCommit.Nodes[n-1].Commit.Rollup != nil {
		return w.HeadCommit.Nodes[n-1].Commit.Rollup
	}
	if n := len(w.Commits.Nodes); n > 0 && w.Commits.Nodes[n-1].Commit.Rollup != nil {
		return w.Commits.Nodes[n-1].Commit.Rollup
	}
	return nil
}

func (r *wireRollup) failing() []Check {
	var out []Check
	for _, n := range r.Contexts.Nodes {
		switch {
		case n.Name != "":
			st := strings.ToUpper(n.Conclusion)
			if st == "FAILURE" || st == "TIMED_OUT" || st == "CANCELLED" || st == "ACTION_REQUIRED" || st == "STARTUP_FAILURE" {
				out = append(out, Check{Name: n.Name, State: st, URL: n.DetailsURL})
			}
		case n.Context != "":
			st := strings.ToUpper(n.State)
			if st == "FAILURE" || st == "ERROR" {
				out = append(out, Check{Name: n.Context, State: st, URL: n.TargetURL})
			}
		}
	}
	return out
}

// lf ends text's lines with "\n" alone: GitHub keeps the "\r\n" its web form
// sends, and a "\r" drawn in a terminal moves the cursor back to column 0.
func lf(text string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
}
