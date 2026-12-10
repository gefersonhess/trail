//go:build integration

package main_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const saverSource = `package store

type Saver interface {
	Save() error
}

type Disk struct{}

func (d *Disk) Save() error { return nil }

type Memory struct{}

func (m *Memory) Save() error { return nil }
`

const handlerSource = `package api

import "example.com/saver/store"

func Handle(s store.Saver) error {
	return s.Save()
}
`

func TestReviewPaths_ThroughAnInterface(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.write(map[string]string{"go.mod": "module example.com/saver\n\ngo 1.22\n", "store/store.go": saverSource, "api/api.go": handlerSource})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{"store/store.go": saverSource[:len(saverSource)-len("func (m *Memory) Save() error { return nil }\n")] +
		"func (m *Memory) Save() error { _ = 1; return nil }\n"})
	r.commit("feature")
	c := startClient(t)

	got := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, got.Error, "%+v", got.Error)
	notes := c.until("review/paths")

	batch := lastPaths(t, notes)
	require.Len(t, batch.Paths, 1)
	path := batch.Paths[0]
	assert.Equal(t, []string{"go:api.Handle"}, path.Entries, "the caller of the interface reaches the method behind it")
	var edges []string
	for _, e := range path.Edges {
		edges = append(edges, fmt.Sprintf("%s>%s %s%v", e.From, e.To, e.Kind, e.Lines))
	}
	assert.Equal(t, []string{"go:api.Handle>go:store.Memory.Save call[6]"}, edges)
}
