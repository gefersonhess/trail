package watch

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
)

// ClassifyDiscussion puts a discussion in its inbox section by the pull
// request rules (ADR 0026). seen.Head is the newest comment the reviewer
// has read, by its GraphQL id: what came after it is new. It returns false
// for a closed discussion, and for one a repository watched for "involved"
// discussions doesn't involve the reviewer in.
func ClassifyDiscussion(host, repo, viewer string, watch config.Watch, d forge.Discussion, seen Seen) (store.Pull, bool) {
	if d.Closed {
		return store.Pull{}, false
	}
	out := store.Pull{
		Kind: store.KindDiscussion, Host: host, Repo: repo, Number: d.Number, Title: d.Title, Author: d.Author,
		URL: d.URL, Body: d.Body, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt, Category: d.Category, Locked: d.Locked,
	}
	all := comments(d)
	if len(all) > 0 {
		out.Latest = all[len(all)-1].NodeID
	}
	readUpTo := time.Time{}
	if i := slices.IndexFunc(all, func(c forge.Comment) bool { return c.NodeID == seen.Head }); i >= 0 {
		readUpTo = all[i].CreatedAt
	}
	unread := func(c forge.Comment) bool { return c.Author != viewer && c.CreatedAt.After(readUpTo) }

	out.Threads = threads(d.Threads, viewer)
	answered := make([]store.Thread, 0, len(out.Threads))
	for _, t := range out.Threads {
		if t.Answered && t.LastAt.After(readUpTo) {
			answered = append(answered, t)
		}
	}
	fresh := make([]forge.Comment, 0, len(all))
	mentions := make([]forge.Comment, 0, len(all))
	for _, c := range all {
		if !unread(c) {
			continue
		}
		fresh = append(fresh, c)
		if mentioned(c.Body, viewer) {
			mentions = append(mentions, c)
		}
	}
	wrote := slices.ContainsFunc(all, func(c forge.Comment) bool { return c.Author == viewer })

	switch {
	case d.Author == viewer:
		out.Section = store.SectionYours
		out.Reason = "yours · " + d.Category
		if len(fresh) > 0 {
			out.Badge = count(len(fresh), "new", "new")
			out.Reason = count(len(fresh), "new comment", "new comments") + " since you looked · " + authors(fresh)
		}
	case len(answered) > 0:
		out.Section = store.SectionWaiting
		out.Badge = count(len(answered), "reply", "replies")
		t := answered[0]
		out.Reason = fmt.Sprintf("%s answered you in “%s”", t.LastBy, threadName(d, t.ID))
	case len(mentions) > 0:
		out.Section = store.SectionWaiting
		out.Badge = "mentioned"
		out.Reason = mentions[len(mentions)-1].Author + " mentioned you"
	default:
		if watch == config.WatchInvolved && !wrote && !mentioned(d.Body, viewer) &&
			!slices.ContainsFunc(all, func(c forge.Comment) bool { return mentioned(c.Body, viewer) }) {
			return store.Pull{}, false
		}
		out.Section = store.SectionWatching
		out.Reason = "by " + d.Author + " · " + d.Category
		if len(fresh) > 0 {
			out.Badge = count(len(fresh), "new", "new")
			out.Reason = count(len(fresh), "new comment", "new comments") + " · " + authors(fresh)
		}
	}
	return out, true
}

// threadName is a discussion thread's first line, which names it.
func threadName(d forge.Discussion, id string) string {
	for _, t := range d.Threads {
		if t.ID == id && len(t.Comments) > 0 {
			return clipText(firstLine(t.Comments[0].Body), threadNameMax)
		}
	}
	return ""
}

// threadNameMax keeps a reason line to one line of the inbox.
const threadNameMax = 50

func clipText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// comments are every comment and reply of d that GitHub still shows,
// oldest first.
func comments(d forge.Discussion) []forge.Comment {
	all := make([]forge.Comment, 0, len(d.Threads))
	for _, t := range d.Threads {
		for _, c := range t.Comments {
			if !c.Deleted {
				all = append(all, c)
			}
		}
	}
	slices.SortStableFunc(all, func(a, b forge.Comment) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return all
}

// mentioned reports whether body @-mentions login as a whole word.
func mentioned(body, login string) bool {
	if login == "" {
		return false
	}
	at := "@" + strings.ToLower(login)
	body = strings.ToLower(body)
	for i := strings.Index(body, at); i >= 0; {
		end := i + len(at)
		if end == len(body) || !isLoginChar(body[end]) {
			return true
		}
		next := strings.Index(body[end:], at)
		if next < 0 {
			return false
		}
		i = end + next
	}
	return false
}

func isLoginChar(b byte) bool {
	return b == '-' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9'
}

// authors are who wrote cs, each once, in the order they first wrote.
func authors(cs []forge.Comment) string {
	var names []string
	for _, c := range cs {
		if !slices.Contains(names, c.Author) {
			names = append(names, c.Author)
		}
	}
	return strings.Join(names, ", ")
}
