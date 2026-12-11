package server

import (
	"container/list"
	"strings"
	"sync"

	"github.com/gefersonhess/trail-server/internal/core"
)

// maxCachedWalks bounds the walk cache: a few dozen reviews' worth of
// reopening, each entry a few hundred nodes at most.
const maxCachedWalks = 64

// walkKey is everything one language's walk depends on: the same key always
// gives the same changed nodes, over the same code.
type walkKey struct {
	root      string
	mergeBase core.Commit
	head      core.Commit
	language  string
	ignore    string
}

func newWalkKey(rv *review, language string) walkKey {
	return walkKey{
		root:      rv.repo.Root(),
		mergeBase: rv.mergeBase,
		head:      rv.head,
		language:  language,
		ignore:    strings.Join(rv.ignore, "\x00"),
	}
}

// walkCache keeps finished walks, least recently used out first (ADR 0015).
// Walks run concurrently, so every access holds mu. An Impact is never
// changed after it's stored, so reviews can share one.
type walkCache struct {
	mu      sync.Mutex
	order   *list.List
	entries map[walkKey]*list.Element
}

type cachedWalk struct {
	key    walkKey
	impact core.Impact
}

func newWalkCache() *walkCache {
	return &walkCache{order: list.New(), entries: map[walkKey]*list.Element{}}
}

func (c *walkCache) get(key walkKey) (core.Impact, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return core.Impact{}, false
	}
	c.order.MoveToFront(e)
	walk, ok := e.Value.(cachedWalk)
	return walk.impact, ok
}

func (c *walkCache) put(key walkKey, impact core.Impact) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[key]; ok {
		e.Value = cachedWalk{key: key, impact: impact}
		c.order.MoveToFront(e)
		return
	}
	c.entries[key] = c.order.PushFront(cachedWalk{key: key, impact: impact})
	for c.order.Len() > maxCachedWalks {
		oldest := c.order.Back()
		if walk, ok := oldest.Value.(cachedWalk); ok {
			delete(c.entries, walk.key)
		}
		c.order.Remove(oldest)
	}
}
