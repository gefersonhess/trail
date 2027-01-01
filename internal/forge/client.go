// Package forge talks to GitHub and GitHub Enterprise Server with the
// reviewer's own credentials (ADR 0016): it reads the pull requests trail
// watch follows and the threads a review shows, and posts the reviewer's
// comments and reviews.
package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// maxResponse bounds one answer from GitHub. The biggest is a repository's
// open pull requests with their threads, well under this.
const maxResponse = 32 << 20

var (
	ErrUnauthorized = errors.New("GitHub refused the credentials")
	ErrNotFound     = errors.New("not found on GitHub")
	// ErrForbidden is a token GitHub knows but won't let do this, such as one
	// not approved for an organization.
	ErrForbidden = errors.New("GitHub doesn't allow this token to")
)

// ErrNoAnswer is a request GitHub may have done without saying so.
var ErrNoAnswer = errors.New("GitHub didn't answer")

type noAnswer struct{ error }

func (e noAnswer) Unwrap() error { return e.error }

func (noAnswer) Is(target error) bool { return target == ErrNoAnswer }

// RateLimitError says the host's API budget is spent until Reset.
type RateLimitError struct {
	Reset time.Time
}

func (e *RateLimitError) Error() string {
	return "GitHub's rate limit is spent until " + e.Reset.Local().Format(time.Kitchen)
}

// Endpoints are where a host's APIs live.
type Endpoints struct {
	REST    string
	GraphQL string
}

// EndpointsFor is github.com's API host, or a GitHub Enterprise Server's
// /api/v3 and /api/graphql.
func EndpointsFor(host string) Endpoints {
	if host == "github.com" {
		return Endpoints{REST: "https://api.github.com", GraphQL: "https://api.github.com/graphql"}
	}
	return Endpoints{REST: "https://" + host + "/api/v3", GraphQL: "https://" + host + "/api/graphql"}
}

// Token returns the reviewer's token for a host when a request needs it.
type Token func(ctx context.Context) (string, error)

type Client struct {
	endpoints Endpoints
	token     Token
	http      *http.Client
}

func New(endpoints Endpoints, token Token, httpClient *http.Client) *Client {
	return &Client{endpoints: endpoints, token: token, http: httpClient}
}

// Budget is what's left of the host's API budget after a call.
type Budget struct {
	Remaining int
	Reset     time.Time
}

func (c *Client) do(ctx context.Context, method, url string, body, out any) (Budget, error) {
	token, err := c.token(ctx)
	if err != nil {
		return Budget{}, fmt.Errorf("getting the token: %w", err)
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return Budget{}, fmt.Errorf("encoding the request: %w", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return Budget{}, fmt.Errorf("building the request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return Budget{}, unanswered(fmt.Errorf("calling GitHub: %w", err))
	}
	defer func() { _ = resp.Body.Close() }()
	budget := budgetOf(resp.Header)
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return budget, noAnswer{fmt.Errorf("reading GitHub's answer: %w", err)}
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return budget, ErrUnauthorized
	case resp.StatusCode == http.StatusNotFound:
		return budget, ErrNotFound
	case (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests) && budget.Remaining == 0:
		return budget, &RateLimitError{Reset: budget.Reset}
	case resp.StatusCode == http.StatusForbidden:
		return budget, fmt.Errorf("%w: %s", ErrForbidden, message(data))
	case resp.StatusCode >= 500:
		return budget, noAnswer{fmt.Errorf("GitHub answered %d: %s", resp.StatusCode, message(data))}
	case resp.StatusCode >= 300:
		return budget, fmt.Errorf("GitHub answered %d: %s", resp.StatusCode, message(data))
	}
	if out == nil || len(data) == 0 {
		return budget, nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return budget, fmt.Errorf("decoding GitHub's answer: %w", err)
	}
	return budget, nil
}

// unanswered is err, as ErrNoAnswer unless the request never reached GitHub.
func unanswered(err error) error {
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return err
	}
	return noAnswer{err}
}

func budgetOf(h http.Header) Budget {
	b := Budget{Remaining: -1}
	if n, err := strconv.Atoi(h.Get("X-RateLimit-Remaining")); err == nil {
		b.Remaining = n
	}
	if n, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		b.Reset = time.Unix(n, 0)
	}
	return b
}

// message is GitHub's own error message, or the start of the body.
func message(body []byte) string {
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &e) == nil && e.Message != "" {
		return e.Message
	}
	const most = 200
	text := strings.TrimSpace(string(body))
	if len(text) > most {
		text = text[:most]
	}
	return text
}

type graphQLError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}

// graphql runs one query. GitHub answers a query's errors with 200 and an
// errors list, which becomes the error here.
func (c *Client) graphql(ctx context.Context, query string, vars map[string]any, out any) (Budget, error) {
	var resp struct {
		Data   json.RawMessage `json:"data"`
		Errors []graphQLError  `json:"errors"`
	}
	budget, err := c.do(ctx, http.MethodPost, c.endpoints.GraphQL, map[string]any{"query": query, "variables": vars}, &resp)
	if err != nil {
		return budget, err
	}
	if len(resp.Errors) > 0 {
		if resp.Errors[0].Type == "NOT_FOUND" {
			return budget, ErrNotFound
		}
		if resp.Errors[0].Type == "RATE_LIMITED" {
			return budget, &RateLimitError{Reset: budget.Reset}
		}
		if resp.Errors[0].Type == "FORBIDDEN" {
			return budget, fmt.Errorf("%w: %s", ErrForbidden, resp.Errors[0].Message)
		}
		return budget, fmt.Errorf("GitHub's GraphQL API: %s", resp.Errors[0].Message)
	}
	if err := json.Unmarshal(resp.Data, out); err != nil {
		return budget, fmt.Errorf("decoding GitHub's answer: %w", err)
	}
	return budget, nil
}

// splitRepo splits "owner/name".
func splitRepo(repo string) (owner, name string, err error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("repository %q isn't owner/name", repo)
	}
	return owner, name, nil
}
