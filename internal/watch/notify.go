package watch

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/store"
)

// Notice is one desktop notification.
type Notice struct {
	Title string
	Body  string
}

// Notices are what changed between two reads of a repository that the
// reviewer asked to hear about: a pull request newly waiting on them, or
// newly asking for their review. One per pull request per change, never
// one per comment.
func Notices(repo config.Repo, before, after []store.Pull) []Notice {
	prev := map[int]store.Pull{}
	hadDiscussions := false
	for _, p := range before {
		prev[p.Number] = p
		hadDiscussions = hadDiscussions || p.IsDiscussion()
	}
	var out []Notice
	for _, p := range after {
		if p.Muted {
			continue
		}
		old, seen := prev[p.Number]
		if p.IsDiscussion() {
			if n, ok := discussionNotice(p, old, seen, hadDiscussions); ok {
				out = append(out, n)
			}
			continue
		}
		if seen && old.Section == p.Section && old.Badge == p.Badge && old.Reason == p.Reason {
			continue
		}
		switch p.Section {
		case store.SectionWaiting:
			kind := config.NotifyReplies
			if strings.Contains(p.Reason, "since your review") && !strings.Contains(p.Reason, "answered") {
				kind = config.NotifyPushes
			}
			if strings.Contains(p.Reason, "again") {
				kind = config.NotifyRequests
			}
			if repo.Notifies(kind) {
				out = append(out, Notice{Title: fmt.Sprintf("%s #%d", p.Repo, p.Number), Body: p.Reason})
			}
		case store.SectionRequested:
			if !seen && repo.Notifies(config.NotifyRequests) {
				out = append(out, Notice{Title: fmt.Sprintf("%s #%d: review requested", p.Repo, p.Number), Body: p.Title})
			}
		case store.SectionYours, store.SectionWatching, store.SectionDone:
		}
	}
	return out
}

// discussionNotice is the notice for a discussion: every new discussion and
// every new comment or reply from someone else, since turning discussions on
// asks for all of them (ADR 0026). The first poll after turning them on
// only learns what is there, so it doesn't announce every old discussion.
func discussionNotice(p, old store.Pull, seen, hadDiscussions bool) (Notice, bool) {
	title := fmt.Sprintf("%s ¶%d", p.Repo, p.Number)
	switch {
	case !hadDiscussions:
		return Notice{}, false
	case !seen:
		return Notice{Title: title + ": new discussion", Body: p.Title + " · " + p.Reason}, true
	case p.Badge != "" && (old.Badge != p.Badge || old.Reason != p.Reason || old.Section != p.Section):
		return Notice{Title: title, Body: p.Reason}, true
	}
	return Notice{}, false
}

// Notifier shows a notice on the desktop.
type Notifier func(ctx context.Context, n Notice) error

// Desktop shows notices with notify-send on Linux and osascript on macOS.
func Desktop(ctx context.Context, n Notice) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		script := fmt.Sprintf("display notification %q with title %q", n.Body, "trail: "+n.Title)
		cmd = exec.CommandContext(ctx, "osascript", "-e", script) //nolint:gosec // G204: osascript with a quoted notification, not a shell.
	} else {
		cmd = exec.CommandContext(ctx, "notify-send", "--app-name=trail", "trail: "+n.Title, n.Body) //nolint:gosec // G204: notify-send with the notice as arguments, not a shell.
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("sending a notification: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
