//go:build integration

package main_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInitialize_SaysWhichServersAreInstalled(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		programs []string
		want     map[string]string
	}{
		{name: "all", programs: []string{"git", "gopls", "rust-analyzer", "jdtls"}, want: map[string]string{"go": "ready", "rust": "ready", "java": "ready"}},
		{name: "none", programs: []string{"git"}, want: map[string]string{"go": "missing", "rust": "missing", "java": "missing"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			server := command(pathWith(t, tt.programs...))
			server.Stdin = strings.NewReader(initialize(1, "1.0") + "\n")
			out, err := server.Output()
			require.NoError(t, err)

			var result struct {
				Languages []struct {
					ID     string `json:"id"`
					Server struct {
						State string `json:"state"`
					} `json:"languageServer"`
				} `json:"languages"`
			}
			require.NoError(t, json.Unmarshal(parse(t, out).Result, &result))
			states := map[string]string{}
			for _, l := range result.Languages {
				states[l.ID] = l.Server.State
			}
			assert.Equal(t, tt.want, states)
		})
	}
}
