//go:build integration

package main_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func commits(id int, review string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"review/commits","params":{"review":%q}}`, id, review)
}

func TestReviewCommits_ListsTheBranchFromTheMergeBase(t *testing.T) {
	t.Parallel()
	r, _, feature := forked(t)
	r.git("checkout", "-q", "feature")
	r.write(map[string]string{"api/more.go": "package api\n"})
	second := r.commit("second on feature")
	c := startClient(t)
	opened := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, opened.Error, "%+v", opened.Error)

	got := c.call(commits(2, "r1"))

	require.Nil(t, got.Error, "%+v", got.Error)
	var result struct {
		Commits []struct {
			ID      string `json:"id"`
			Short   string `json:"short"`
			Subject string `json:"subject"`
			Author  string `json:"author"`
			Date    string `json:"date"`
		} `json:"commits"`
	}
	require.NoError(t, json.Unmarshal(got.Result, &result))
	var subjects, ids []string
	for _, commit := range result.Commits {
		subjects = append(subjects, commit.Subject)
		ids = append(ids, commit.ID)
		assert.NotEmpty(t, commit.Author)
		assert.Regexp(t, `^\d{4}-\d{2}-\d{2}T`, commit.Date)
		assert.True(t, len(commit.Short) >= 7 && len(commit.Short) < len(commit.ID) && commit.ID[:len(commit.Short)] == commit.Short)
	}
	assert.Equal(t, []string{"feature", "second on feature"}, subjects, "oldest first, and main's later commit isn't the branch's")
	assert.Equal(t, []string{feature, second}, ids)
}

func TestReviewCommits_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		request  string
		wantCode int
	}{
		{name: "unknown review", request: commits(1, "r9"), wantCode: 1004},
		{name: "missing review", request: `{"jsonrpc":"2.0","id":1,"method":"review/commits","params":{}}`, wantCode: -32602},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := startClient(t)

			got := c.call(tt.request)

			require.NotNil(t, got.Error)
			assert.Equal(t, tt.wantCode, got.Error.Code, got.Error.Message)
		})
	}
}
