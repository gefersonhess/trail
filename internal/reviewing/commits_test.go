package reviewing_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/store"
)

func TestSession_SomeOfTheCommits(t *testing.T) {
	t.Parallel()
	gh := &github{}
	page := review(t, gh, file, store.ReviewState{ReviewedHead: "c1", Comments: []store.Comment{{
		ID: "1", Path: "a.go", Side: store.SideHead, Line: 3, Body: "why?",
	}}})
	type run struct{ First, Last string }
	var commits struct {
		Commits []struct{ ID string }
		Since   *int
		Run     *run
	}
	var outline struct{ Commits struct{ Base, Head string } }
	wait := func(want *run, base, head string) {
		t.Helper()
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			commits.Run = nil
			assert.NoError(c, json.Unmarshal([]byte(page.part("commits")), &commits))
			assert.NoError(c, json.Unmarshal([]byte(page.part("outline")), &outline))
			assert.Equal(c, want, commits.Run)
			assert.Equal(c, base, outline.Commits.Base)
			assert.Equal(c, head, outline.Commits.Head)
		}, 5*time.Second, 5*time.Millisecond)
	}
	wait(nil, "b", "h")
	require.NotNil(t, commits.Since)
	assert.Equal(t, 2, *commits.Since)

	require.NoError(t, page.ask(t, "commits", `{"first":"c1","last":"c2"}`))
	wait(&run{"c1", "c2"}, "c1^", "c2")
	assert.Len(t, commits.Commits, 3, "the others can still be chosen")
	require.ErrorContains(t, page.ask(t, "send", `{}`), "show the whole change")
	require.ErrorContains(t, page.ask(t, "post", `{"path":"a.go","side":"base","line":1,"kind":"nit","body":"x"}`), "show the whole change")
	assert.Empty(t, gh.posted())
	state, err := page.store.ReviewState(t.Context(), key)
	require.NoError(t, err)
	assert.Equal(t, "h", state.LastHead)

	for _, unknown := range []string{`{"first":"c2","last":"c1"}`, `{"first":"main","last":"main"}`} {
		require.Error(t, page.ask(t, "commits", unknown))
	}
	require.NoError(t, page.ask(t, "commits", `{}`))
	wait(nil, "b", "h")
	require.NoError(t, page.ask(t, "send", `{}`))
	assert.Len(t, gh.posted(), 1)
}
