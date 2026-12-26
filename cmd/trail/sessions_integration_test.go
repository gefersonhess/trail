//go:build integration

package main_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// pictures are the names of those the line brings.
func (l screenLine) pictures() []string {
	var out []string
	for name, data := range l.Page {
		if strings.HasPrefix(name, "pic") && string(data) != "null" {
			out = append(out, name)
		}
	}
	return out
}

func folderWithDiagram(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "start"},
	} {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	doc := "# States\n\n```mermaid\nstateDiagram-v2\n  [*] --> New\n  New --> [*]\n```\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "states.md"), []byte(doc), 0o600))
	return dir
}

// A picture is far larger than the rows around it, so it is sent once, and
// again only to a page that starts over.
func TestSessions_APictureIsSentOnce(t *testing.T) {
	t.Parallel()
	s := startSessions(t)
	folder, err := json.Marshal(folderWithDiagram(t))
	require.NoError(t, err)
	s.send(t, `{"screen":"a","start":{"person":"ana","cols":140,"rows":60,"discuss":true,"folder":`+string(folder)+`}}`)
	s.until(t, "a", drew("states.md"))
	s.send(t, `{"screen":"a","input":"\r"}`)
	var sent []string
	s.until(t, "a", func(_ string, line screenLine) bool {
		sent = line.pictures()
		return len(sent) > 0
	})

	s.send(t, `{"screen":"a","input":"?"}`)
	s.until(t, "a", func(_ string, line screenLine) bool {
		require.Empty(t, line.pictures())
		_, popup := line.Page["popup"]
		return popup
	})
	s.send(t, `{"screen":"a","size":[140,60]}`)
	s.until(t, "a", func(_ string, line screenLine) bool {
		if len(line.pictures()) == 0 {
			return false
		}
		require.ElementsMatch(t, sent, line.pictures())
		return true
	})
}
