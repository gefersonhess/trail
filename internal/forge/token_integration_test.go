//go:build integration

package forge_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/forge"
)

// fakeGH puts a gh on PATH that prints its arguments' host's token, counts
// its calls in a file, and fails for an unknown host.
func fakeGH(t *testing.T) (calls string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls")
	script := `#!/bin/sh
echo x >> "` + calls + `"
[ "$4" = "github.acme.internal" ] || { echo "not logged in to $4" >&2; exit 1; }
echo "  token-for-$4  "
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o700))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls
}

func TestGHToken(t *testing.T) {
	calls := fakeGH(t)
	token := forge.GHToken("github.acme.internal")

	first, err := token(context.Background())
	require.NoError(t, err)
	second, err := token(context.Background())
	require.NoError(t, err)

	assert.Equal(t, "token-for-github.acme.internal", first)
	assert.Equal(t, first, second)
	data, err := os.ReadFile(calls)
	require.NoError(t, err)
	assert.Equal(t, "x\n", string(data), "asked once, then kept in memory")
}

func TestGHToken_NotLoggedIn(t *testing.T) {
	fakeGH(t)

	_, err := forge.GHToken("github.com")(context.Background())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "not logged in to github.com")
}
