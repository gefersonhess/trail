package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/gefersonhess/trail/internal/reviewing"
)

// discussWait is long because the first message to a session may have to start
// its agent's process.
const discussWait = time.Minute

var errDiscussLate = errors.New("the session didn't answer: look in its chat before sending again")

// discuss is what a reviewer says to the agent of the session around the
// screen, as a line of trail sessions.
type discuss struct {
	ID       int    `json:"id"`
	Host     string `json:"host"`
	Repo     string `json:"repo"`
	Number   int    `json:"number"`
	Title    string `json:"title"`
	URL      string `json:"url,omitempty"`
	Head     string `json:"head"`
	About    string `json:"about"`
	Material string `json:"material"`
	Text     string `json:"text"`
	// Ask names a question whose answer a page shows beside the code.
	Ask           string `json:"ask,omitempty"`
	OthersMayRead bool   `json:"othersMayRead,omitempty"`
	// Discussion says that Number is a discussion's.
	Discussion bool `json:"discussion,omitempty"`
	// Folder is a checkout of the pull request, on a message to its own chat
	// rather than the session around the screen. That chat opens, and gets the
	// message when Text isn't empty.
	Folder string `json:"folder,omitempty"`
}

type discussed struct {
	ID int `json:"id"`
	// OthersCanRead means it wasn't sent, because others can open the session.
	OthersCanRead bool `json:"othersCanRead"`
	// Session is the chat it went to.
	Session string `json:"session"`
	Error   string `json:"error"`
}

// talk matches the answers a screen gets with what it said.
type talk struct {
	mu      sync.Mutex
	last    int
	waiting map[int]chan discussed
}

func (t *talk) say(ctx context.Context, m reviewing.ChatMessage, folder string, send func(discuss)) (session string, err error) {
	answered := make(chan discussed, 1)
	t.mu.Lock()
	t.last++
	id := t.last
	t.waiting[id] = answered
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		delete(t.waiting, id)
	}()

	send(discuss{
		ID: id, Host: m.Pull.Host, Repo: m.Pull.Repo, Number: m.Pull.Number,
		Title: m.Title, URL: m.URL, Head: m.Head, Discussion: m.Discussion,
		About: m.About, Material: m.Material, Text: m.Text, Ask: m.Ask, OthersMayRead: m.OthersMayRead, Folder: folder,
	})
	ctx, cancel := context.WithTimeoutCause(ctx, discussWait, errDiscussLate)
	defer cancel()
	select {
	case a := <-answered:
		switch {
		case a.OthersCanRead:
			return "", reviewing.ErrOthersCanRead
		case a.Error != "":
			return "", errors.New(a.Error)
		}
		return a.Session, nil
	case <-ctx.Done():
		return "", fmt.Errorf("waiting for the session: %w", context.Cause(ctx))
	}
}

func (t *talk) answer(a discussed) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if answered, ok := t.waiting[a.ID]; ok {
		delete(t.waiting, a.ID)
		answered <- a
	}
}
