package main

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/team"
)

// waitingShown is how many of the waiting pull requests a line names.
const waitingShown = 5

type follow struct {
	Person string      `json:"person"`
	Own    bool        `json:"own"`
	Tokens []hostToken `json:"tokens"`
}

type waiting struct {
	Count int           `json:"count"`
	First []waitingPull `json:"first"`
	News  bool          `json:"news,omitempty"`
}

type waitingPull struct {
	Name   string `json:"name"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

// follow tells what needs a person until its screen is ended.
func (h *hub) follow(ctx context.Context, id string, begin follow, queue <-chan toScreen) (err error) {
	person, err := h.join(ctx, begin.Person, begin.Own, begin.Tokens)
	if err != nil {
		return fmt.Errorf("following: %w", err)
	}
	defer func() { err = errors.Join(err, person.Leave()) }()
	following, stop := context.WithCancel(ctx)
	var watching sync.WaitGroup
	defer watching.Wait()
	defer stop()
	guard.Go(ctx, &watching, func() {
		defer stop()
		for {
			select {
			case _, open := <-queue:
				if !open {
					return
				}
			case <-following.Done():
				return
			}
		}
	})
	err = person.Follow(following, func(w team.Waiting) { h.send(fromScreen{Screen: id, Waiting: waitingLine(w)}) })
	if errors.Is(err, context.Canceled) && ctx.Err() == nil {
		return nil
	}
	return err
}

func waitingLine(w team.Waiting) *waiting {
	line := &waiting{Count: len(w.Pulls), First: []waitingPull{}, News: w.News}
	for _, p := range w.Pulls[:min(len(w.Pulls), waitingShown)] {
		line.First = append(line.First, waitingPull{Name: fmt.Sprintf("%s#%d", p.Repo, p.Number), Title: p.Title, Reason: p.Reason})
	}
	return line
}
