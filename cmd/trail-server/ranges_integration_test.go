//go:build integration

package main_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReviewOpen_NodesKeepBothRangesAndSayWhenTheyAreTests(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.write(map[string]string{
		"go.mod":            "module example.com/shop\n\ngo 1.24\n",
		"svc/svc.go":        "package svc\n\nfunc Changed() {\n\t_ = 1\n}\n\nfunc Gone() {}\n",
		"svc/svc_test.go":   "package svc\n\nimport \"testing\"\n\nfunc TestChanged(t *testing.T) { Changed() }\n",
		"svc/other_test.go": "package svc\n",
	})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{
		"svc/svc.go":      "package svc\n\n// Changed moved down a line.\nfunc Changed() {\n\t_ = 2\n}\n\nfunc New() {}\n",
		"svc/svc_test.go": "package svc\n\nimport \"testing\"\n\nfunc TestChanged(t *testing.T) {\n\tChanged()\n}\n",
	})
	r.commit("feature")
	c := startClient(t)

	got := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))

	require.Nil(t, got.Error, "%+v", got.Error)
	var result struct {
		Files []struct {
			Path string `json:"path"`
			Test bool   `json:"test"`
		} `json:"files"`
		Nodes []struct {
			ID        string  `json:"id"`
			Status    string  `json:"status"`
			Lines     [2]int  `json:"lines"`
			BaseLines *[2]int `json:"baseLines"`
			Test      bool    `json:"test"`
		} `json:"nodes"`
	}
	require.NoError(t, json.Unmarshal(got.Result, &result))
	files := map[string]bool{}
	for _, f := range result.Files {
		files[f.Path] = f.Test
	}
	assert.Equal(t, map[string]bool{"svc/svc.go": false, "svc/svc_test.go": true}, files)
	type node struct {
		status      string
		lines, base [2]int
		hasBase     bool
		test        bool
	}
	nodes := map[string]node{}
	for _, n := range result.Nodes {
		got := node{status: n.Status, lines: n.Lines, test: n.Test}
		if n.BaseLines != nil {
			got.base, got.hasBase = *n.BaseLines, true
		}
		nodes[n.ID] = got
	}
	assert.Equal(t, map[string]node{
		"go:svc.Changed":     {status: "changed", lines: [2]int{4, 6}, base: [2]int{3, 5}, hasBase: true},
		"go:svc.New":         {status: "added", lines: [2]int{8, 8}},
		"go:svc.Gone":        {status: "deleted", lines: [2]int{7, 7}, base: [2]int{7, 7}, hasBase: true},
		"go:svc.TestChanged": {status: "changed", lines: [2]int{5, 7}, base: [2]int{5, 5}, hasBase: true, test: true},
	}, nodes)
	assert.NotContains(t, string(got.Result), `"baseLines":null`, "an added node leaves baseLines out")
}
