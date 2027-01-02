package server

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gefersonhess/trail/internal/protocol"
)

func (s *session) commits(ctx context.Context, raw json.RawMessage) (any, error) {
	params, err := protocol.ParseReviewParams(raw)
	if err != nil {
		return nil, protocol.NewError(protocol.InvalidParams, err.Error())
	}
	rv, err := s.review(ctx, params.Review)
	if err != nil {
		return nil, err
	}
	log, err := rv.repo.Log(ctx, rv.mergeBase, rv.head)
	if err != nil {
		return nil, fmt.Errorf("listing the review's commits: %w", err)
	}
	result := protocol.CommitsResult{Commits: make([]protocol.Commit, len(log))}
	for i, c := range log {
		result.Commits[i] = protocol.Commit{ID: string(c.ID), Short: c.Short, Subject: c.Subject, Author: c.Author, Date: c.Date, Merge: c.Merge}
	}
	return result, nil
}
