//go:build integration

package main_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const apiBase = `package users

// User is a user.
type User struct{ Name string }

// NewUser makes a user.
func NewUser(name string) User {
	return User{Name: name}
}

func helper() int { return 1 }

// Old is going away.
func Old() {}

type Store struct{}

// Save saves.
func (s *Store) Save(u User) error {
	return nil
}
`

const apiFeature = `package users

// User is a user.
type User struct{ Name string }

// NewUser makes a user with an email.
func NewUser(name, email string) User {
	return User{Name: name + email}
}

func helper() int { return 2 }

// Lookup finds a user.
func Lookup(name string) (User, bool) {
	return User{}, false
}

type Store struct{}

// Save saves.
func (s *Store) Save(u User) error {
	_ = u
	return nil
}
`

func TestReviewProjections(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.write(map[string]string{
		"go.mod":         "module example.com/users\n\ngo 1.22\n\nrequire (\n\tgithub.com/a/one v1.0.0\n\tgithub.com/b/two v1.2.0 // indirect\n)\n",
		"users/users.go": apiBase,
	})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{
		"go.mod":         "module example.com/users\n\ngo 1.22\n\nrequire (\n\tgithub.com/a/one v1.1.0\n\tgithub.com/b/two v1.2.0 // indirect\n\tgithub.com/c/three v0.3.0\n)\n",
		"users/users.go": apiFeature,
	})
	r.commit("feature")
	c := startClient(t)
	openShop(t, c, r)

	got := c.call(`{"jsonrpc":"2.0","id":2,"method":"review/projections","params":{"review":"r1"}}`)

	require.Nil(t, got.Error, "%+v", got.Error)
	var result struct {
		Kinds []struct {
			Kind    string `json:"kind"`
			Entries []struct {
				Change   string `json:"change"`
				Subject  string `json:"subject"`
				Detail   string `json:"detail"`
				Before   string `json:"before"`
				Breaking bool   `json:"breaking"`
			} `json:"entries"`
		} `json:"kinds"`
	}
	require.NoError(t, json.Unmarshal(got.Result, &result))
	require.Len(t, result.Kinds, 2)
	api := map[string]string{}
	for _, e := range result.Kinds[0].Entries {
		api[e.Subject] = e.Change
		if e.Subject == "NewUser" {
			assert.Equal(t, "func NewUser(name, email string) User", e.Detail)
			assert.Equal(t, "func NewUser(name string) User", e.Before)
			assert.True(t, e.Breaking)
		}
	}
	assert.Equal(t, "api", result.Kinds[0].Kind)
	assert.Equal(t, map[string]string{"NewUser": "changed", "Lookup": "added", "Old": "removed"}, api,
		"helper isn't public, and Save's signature is the same")
	deps := map[string]string{}
	for _, e := range result.Kinds[1].Entries {
		deps[e.Subject] = e.Change + " " + e.Before + " " + e.Detail
	}
	assert.Equal(t, map[string]string{"github.com/a/one": "changed v1.0.0 v1.1.0", "github.com/c/three": "added  v0.3.0"}, deps)
}

func TestReviewProjections_UnknownReview(t *testing.T) {
	t.Parallel()

	got := startClient(t).call(`{"jsonrpc":"2.0","id":2,"method":"review/projections","params":{"review":"r9"}}`)

	require.NotNil(t, got.Error)
	assert.Equal(t, 1004, got.Error.Code)
}

// A call on a line the change added or rewrote is an added edge; one on an
// untouched line, unchanged.
func TestReviewPaths_EdgeStatus(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.write(map[string]string{
		"go.mod":    "module example.com/shop\n\ngo 1.22\n",
		"shop.go":   "package shop\n\nfunc Checkout(n int) int {\n\treturn Total(n)\n}\n\nfunc Total(n int) int {\n\treturn n\n}\n",
		"report.go": "package shop\n\nfunc Report(n int) int {\n\treturn Total(n)\n}\n",
	})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{
		"shop.go": "package shop\n\nfunc Checkout(n int) int {\n\treturn Total(n) + Tax(n)\n}\n\nfunc Total(n int) int {\n\treturn n * 2\n}\n\nfunc Tax(n int) int {\n\treturn n / 10\n}\n",
	})
	r.commit("feature")
	c := startClient(t)
	openShop(t, c, r)

	batch := lastPaths(t, c.until("review/paths"))

	status := map[string]string{}
	for _, p := range batch.Paths {
		for _, e := range p.Edges {
			status[e.From+" > "+e.To] = e.Status
		}
	}
	assert.Equal(t, "added", status["go:shop.Checkout > go:shop.Tax"], "%v", status)
	assert.Equal(t, "added", status["go:shop.Checkout > go:shop.Total"], "the line was rewritten: %v", status)
	assert.Equal(t, "unchanged", status["go:shop.Report > go:shop.Total"], "%v", status)
}
