package tui_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gefersonhess/trail/internal/tui"
)

func TestPage_ReviewsListsEverySectionAndTheDetails(t *testing.T) {
	t.Parallel()
	db, _ := inboxStore(t)
	tm := run(t, tui.Options{Version: "test", Page: true, Store: db})
	waitForText(t, tm, "Split settlement batches")

	view := quit(t, tm)

	assert.Regexp(t, `(?s)Store user emails on signup.*Split settlement batches.*marta answered your blocking thread`, view,
		"one list holds every section, and the details say what happened to the pull request at the cursor")
	assert.Contains(t, view, "accounts/api")
}

func TestPage_ASectionKeyLeavesOnlyThatSection(t *testing.T) {
	t.Parallel()
	db, _ := inboxStore(t)
	tm := run(t, tui.Options{Version: "test", Page: true, Store: db})
	waitForText(t, tm, "Store user emails on signup")
	tm.Send(runes("2"))
	waitForText(t, tm, "requested by jonas")

	view := quit(t, tm)

	assert.Contains(t, view, "Split settlement batches")
	assert.NotContains(t, view, "Store user emails on signup")
}
