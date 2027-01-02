package reviewing_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/store"
)

type note struct {
	ID, Path, Side, Body string
	Line, EndLine        int
	Gone                 bool
}

func (r *reviewer) notes(t *testing.T) []note {
	t.Helper()
	var out []note
	require.NoError(t, json.Unmarshal([]byte(r.part("notes")), &out))
	return out
}

func TestSession_NotesFollowTheirText(t *testing.T) {
	t.Parallel()
	page := review(t, &github{}, file, store.ReviewState{Notes: []store.Note{
		{ID: "moved", Path: "a.go", Side: store.SideHead, Line: 9, Anchor: "func A() {}", Body: "look again"},
		{ID: "gone", Path: "a.go", Side: store.SideHead, Line: 2, Anchor: "func B() {}", Body: "where?"},
	}})
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		assert.Equal(c, []note{
			{ID: "moved", Path: "a.go", Side: "head", Line: 3, Body: "look again"},
			{ID: "gone", Path: "a.go", Side: "head", Line: 2, Body: "where?", Gone: true},
		}, page.notes(t))
	}, 5*time.Second, 5*time.Millisecond)
}

func TestSession_WritesNotesOnlyTheReviewerSees(t *testing.T) {
	t.Parallel()
	gh := &github{}
	page := review(t, gh, file, store.ReviewState{})
	require.NoError(t, page.ask(t, "note", `{"path":"a.go","side":"head","line":1,"endLine":3,"body":" ask bo "}`))
	notes := page.notes(t)
	require.Len(t, notes, 1)
	id := notes[0].ID
	assert.Equal(t, note{ID: id, Path: "a.go", Side: "head", Line: 1, EndLine: 3, Body: "ask bo"}, notes[0])
	require.Error(t, page.ask(t, "note", `{"path":"a.go","side":"head","line":9,"body":"x"}`))

	require.ErrorContains(t, page.ask(t, "send", `{}`), "nothing to send")
	require.NoError(t, page.ask(t, "note", `{"id":"`+id+`","body":"asked"}`))
	assert.Equal(t, "asked", page.notes(t)[0].Body)
	require.NoError(t, page.ask(t, "note", `{"id":"`+id+`","body":""}`))
	assert.Empty(t, page.notes(t))
	assert.Empty(t, gh.posted())
}

func TestSession_Image(t *testing.T) {
	t.Parallel()
	page := review(t, &github{}, file, store.ReviewState{})
	got, err := page.Ask(t.Context(), "image", json.RawMessage(`{"path":"a.png","side":"head"}`))
	require.NoError(t, err)
	said, err := json.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, `{"format":"png","data":"aGk=","width":1,"height":1}`, string(said))
}
