// Package watch is trail watch (ADR 0016): it polls each host for the pull
// requests the reviewer follows, puts each in an inbox section by the rules
// here, keeps bare clones up to date and sends desktop notifications.
package watch

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
)

// Seen is what the reviewer has done that GitHub doesn't know: the head they
// last looked at.
type Seen struct {
	Head string
	// Same reports whether the pull request changes the same thing now as at
	// a head from before: one that only merged its base, was rebased or
	// reformatted does. Nil means any other head is a change.
	Same func(head string) bool
}

func (s Seen) changed(from, to string) bool {
	return from != to && (s.Same == nil || !s.Same(from))
}

// Classify puts a pull request in its inbox section, with a badge and a line
// saying why. It returns false for one the reviewer doesn't follow: a
// repository watched for "involved" pull requests only, and one they have
// no part in.
func Classify(host, repo, viewer string, watch config.Watch, p forge.PullRequest, seen Seen) (store.Pull, bool) {
	out := store.Pull{
		Kind: store.KindPull, Host: host, Repo: repo, Number: p.Number, Title: p.Title, Author: p.Author, URL: p.URL, Body: p.Body,
		BaseRef: p.BaseRef, HeadRef: p.HeadRef, BaseSHA: p.BaseSHA, HeadSHA: p.HeadSHA, Draft: p.Draft,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, Checks: strings.ToLower(p.Checks),
	}
	for _, i := range p.Issues {
		out.Issues = append(out.Issues, fmt.Sprintf("#%d", i))
	}
	for _, c := range p.FailingChecks {
		out.Failing = append(out.Failing, store.Check{Name: c.Name, URL: c.URL})
	}
	latest := latestReviews(p.Reviews)
	for _, state := range latest {
		if state.State == "APPROVED" {
			out.Approvals++
		}
	}
	out.Threads = threads(p.Threads, viewer)
	mine, hasMine := latest[viewer]
	if hasMine {
		out.Since = since(p.Commits, mine.Commit)
	}
	requested := slices.Contains(p.Requested, viewer)
	if requested {
		out.RequestedBy = requester(p.Events, viewer)
	}

	answered := 0
	var answeredOn *store.Thread
	for i, t := range out.Threads {
		if t.Answered && !t.Resolved {
			answered++
			if answeredOn == nil {
				answeredOn = &out.Threads[i]
			}
		}
	}
	pushed := hasMine && mine.Commit != "" && seen.changed(mine.Commit, p.HeadSHA)
	if !pushed {
		// Merging the base brings its commits along, and none is news.
		out.Since = nil
	}

	switch {
	case p.Author == viewer:
		out.Section = store.SectionYours
		out.Badge, out.Reason = yours(p, latest, viewer)
	case answeredOn != nil:
		out.Section = store.SectionWaiting
		out.Badge = count(answered, "reply", "replies")
		t := answeredOn
		out.Reason = fmt.Sprintf("%s answered your %sthread on %s", t.LastBy, kindWord(t.Kind), place(*t))
		if pushed {
			out.Reason += " · " + count(len(out.Since), "push", "pushes") + " since your review"
		}
	case requested && hasMine:
		out.Section = store.SectionWaiting
		out.Badge = "again"
		out.Reason = "your review was requested again"
		if out.RequestedBy != "" {
			out.Reason = out.RequestedBy + " asked for your review again"
		}
		if pushed {
			out.Reason += " · " + count(len(out.Since), "commit", "commits") + " since your review"
		}
	case pushed && hasMine && mine.State != "APPROVED":
		out.Section = store.SectionWaiting
		out.Badge = count(len(out.Since), "new", "new")
		out.Reason = count(len(out.Since), "commit", "commits") + " since your review"
		if len(out.Since) > 0 {
			out.Reason += ": " + out.Since[0].Subject
		}
	case requested:
		out.Section = store.SectionRequested
		out.Badge = "new"
		out.Reason = "review requested"
		if out.RequestedBy != "" {
			out.Reason = "requested by " + out.RequestedBy
		}
	default:
		involved := hasMine || len(out.Threads) > 0 || slices.ContainsFunc(p.Threads, func(t forge.Thread) bool {
			return slices.ContainsFunc(t.Comments, func(c forge.Comment) bool { return c.Author == viewer })
		})
		if watch == config.WatchInvolved && !involved {
			return store.Pull{}, false
		}
		out.Section = store.SectionWatching
		if seen.changed(seen.Head, p.HeadSHA) {
			out.Badge = "updated"
		}
		out.Reason = "by " + p.Author
		if p.Draft {
			out.Reason += " · draft"
		}
	}
	return out, true
}

func yours(p forge.PullRequest, latest map[string]forge.Review, viewer string) (badge, reason string) {
	var changes []string
	for author, r := range latest {
		if author != viewer && r.State == "CHANGES_REQUESTED" {
			changes = append(changes, author)
		}
	}
	slices.Sort(changes)
	unanswered := 0
	for _, t := range p.Threads {
		if t.Resolved || len(t.Comments) == 0 {
			continue
		}
		if last := t.Comments[len(t.Comments)-1]; last.Author != viewer {
			unanswered++
		}
	}
	switch {
	case len(changes) > 0:
		return "changes", strings.Join(changes, ", ") + " requested changes"
	case strings.EqualFold(p.Checks, "FAILURE") || strings.EqualFold(p.Checks, "ERROR"):
		return "failing", "checks are failing"
	case unanswered > 0:
		return count(unanswered, "comment", "comments"), count(unanswered, "thread", "threads") + " waiting on your answer"
	}
	reason = "yours"
	if len(p.Requested) > 0 {
		reason = "waiting on " + strings.Join(p.Requested, ", ")
	}
	return "", reason
}

// latestReviews is each author's last review that set a state.
func latestReviews(reviews []forge.Review) map[string]forge.Review {
	out := map[string]forge.Review{}
	for _, r := range reviews {
		if r.State == "PENDING" {
			continue
		}
		if prev, ok := out[r.Author]; !ok || !r.SubmittedAt.Before(prev.SubmittedAt) {
			if r.State == "COMMENTED" && ok && prev.State != "COMMENTED" {
				r.State = prev.State
			}
			out[r.Author] = r
		}
	}
	return out
}

// threads are the review threads the viewer wrote in, with whether someone
// else wrote last.
func threads(all []forge.Thread, viewer string) []store.Thread {
	var out []store.Thread
	for _, t := range all {
		if len(t.Comments) == 0 {
			continue
		}
		var first *forge.Comment
		for i, c := range t.Comments {
			if c.Author == viewer {
				first = &t.Comments[i]
				break
			}
		}
		if first == nil {
			continue
		}
		last := t.Comments[len(t.Comments)-1]
		kind, text := splitKind(first.Body)
		out = append(out, store.Thread{
			ID: t.ID, Path: t.Path, Line: t.Line, Resolved: t.Resolved, Outdated: t.Outdated,
			LastBy: last.Author, LastAt: last.CreatedAt, Answered: last.Author != viewer, Kind: kind, First: firstLine(text),
		})
	}
	return out
}

// splitKind reads the kind trail writes first in a comment, as "**nit**: ".
func splitKind(body string) (kind, rest string) {
	for _, k := range []string{"blocking", "question", "nit"} {
		if after, ok := strings.CutPrefix(body, "**"+k+"**: "); ok {
			return k, after
		}
	}
	return "", body
}

func since(commits []forge.Commit, reviewed string) []store.Commit {
	at := slices.IndexFunc(commits, func(c forge.Commit) bool { return c.SHA == reviewed })
	var out []store.Commit
	for i := len(commits) - 1; i > at; i-- {
		out = append(out, store.Commit{SHA: commits[i].SHA, Subject: commits[i].Subject})
	}
	return out
}

func requester(events []forge.RequestEvent, viewer string) string {
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Reviewer == viewer {
			return events[i].Actor
		}
	}
	return ""
}

func kindWord(kind string) string {
	if kind == "" {
		return ""
	}
	return kind + " "
}

func place(t store.Thread) string {
	if t.Line > 0 {
		return fmt.Sprintf("%s:%d", t.Path, t.Line)
	}
	return t.Path
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func firstLine(s string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return first
}
