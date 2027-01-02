package reviewing_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

func TestRebase(t *testing.T) {
	t.Parallel()
	comment := func(id, body string) store.Comment { return store.Comment{ID: id, Body: body} }
	state := func(seen map[string]bool, comments ...store.Comment) store.ReviewState {
		return store.ReviewState{Seen: seen, Comments: comments}
	}
	tests := []struct {
		name               string
		base, mine, theirs store.ReviewState
		want               store.ReviewState
	}{
		{
			name:   "each side's own changes stay",
			base:   state(map[string]bool{"h1": true}, comment("a", "one")),
			mine:   state(map[string]bool{"h1": true, "h2": true}, comment("a", "one"), comment("b", "mine")),
			theirs: state(map[string]bool{"h1": true, "h3": true}, comment("a", "edited"), comment("c", "theirs")),
			want:   state(map[string]bool{"h1": true, "h2": true, "h3": true}, comment("a", "edited"), comment("b", "mine"), comment("c", "theirs")),
		},
		{
			name:   "what I removed stays removed",
			base:   state(map[string]bool{"h1": true, "h2": true}, comment("a", "one"), comment("b", "two")),
			mine:   state(map[string]bool{"h2": true}, comment("b", "two")),
			theirs: state(map[string]bool{"h1": true, "h2": true}, comment("a", "one"), comment("b", "two")),
			want:   state(map[string]bool{"h2": true}, comment("b", "two")),
		},
		{
			name:   "what they removed isn't brought back",
			base:   state(map[string]bool{"h1": true}, comment("a", "one")),
			mine:   state(map[string]bool{"h1": true}, comment("a", "one")),
			theirs: state(nil),
			want:   state(map[string]bool{}),
		},
		{
			name:   "of two edits of one comment mine stays",
			base:   state(nil, comment("a", "one")),
			mine:   state(nil, comment("a", "mine")),
			theirs: state(nil, comment("a", "theirs")),
			want:   state(map[string]bool{}, comment("a", "mine")),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := reviewing.Rebase(tt.base, tt.mine, tt.theirs)
			assert.Equal(t, len(tt.want.Seen), len(got.Seen))
			for h := range tt.want.Seen {
				assert.True(t, got.Seen[h], h)
			}
			assert.Equal(t, tt.want.Comments, got.Comments)
		})
	}
}
