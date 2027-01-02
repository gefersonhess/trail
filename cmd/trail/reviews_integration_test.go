//go:build integration

package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type outline struct {
	Nodes map[string]struct {
		Short  string   `json:"short"`
		Status string   `json:"status"`
		Hunks  []string `json:"hunks"`
	} `json:"nodes"`
	Paths []struct {
		Rows []struct {
			Node  string `json:"node"`
			Depth int    `json:"depth"`
		} `json:"rows"`
	} `json:"paths"`
	Stops []struct {
		Node string `json:"node"`
		File string `json:"file"`
	} `json:"stops"`
	Callers map[string][]struct {
		Node  string `json:"node"`
		Lines []int  `json:"lines"`
	} `json:"callers"`
}

// stops are what has a number, by name.
func (o outline) stops() []string {
	var out []string
	for _, s := range o.Stops {
		if s.Node == "" {
			out = append(out, s.File)
			continue
		}
		out = append(out, o.Nodes[s.Node].Short)
	}
	return out
}

func (o outline) node(t *testing.T, short string) string {
	t.Helper()
	for id, n := range o.Nodes {
		if n.Short == short {
			return id
		}
	}
	require.Fail(t, "no function "+short)
	return ""
}

// reviewPage is a page's side of one review.
type reviewPage struct {
	*sessions
	screen  string
	calls   int
	about   string
	outline outline
	seen    []string
	facts   facts
}

type facts struct {
	Why      string   `json:"why"`
	Untested []string `json:"untested"`
	API      []struct {
		Change, Subject, Path string
		Line                  int
	} `json:"api"`
}

// take reads the next line of the review, keeping its parts.
func (p *reviewPage) take(t *testing.T) screenLine {
	t.Helper()
	var got screenLine
	p.until(t, p.screen, func(line screenLine) bool {
		got = line
		return true
	})
	if raw, ok := got.Parts["about"]; ok {
		var about struct {
			Status string `json:"status"`
		}
		require.NoError(t, json.Unmarshal(raw, &about))
		p.about = about.Status
	}
	if raw, ok := got.Parts["outline"]; ok {
		p.outline = outline{}
		require.NoError(t, json.Unmarshal(raw, &p.outline))
	}
	if raw, ok := got.Parts["marks"]; ok {
		var marks struct {
			Seen []string `json:"seen"`
		}
		require.NoError(t, json.Unmarshal(raw, &marks))
		p.seen = marks.Seen
	}
	if raw, ok := got.Parts["facts"]; ok {
		p.facts = facts{}
		require.NoError(t, json.Unmarshal(raw, &p.facts))
	}
	return got
}

func (p *reviewPage) wait(t *testing.T, ready func() bool) {
	t.Helper()
	for !ready() {
		p.take(t)
	}
}

func (p *reviewPage) ask(t *testing.T, method, params string, out any) string {
	t.Helper()
	p.calls++
	p.send(t, fmt.Sprintf(`{"screen":%q,"call":{"id":%d,"method":%q,"params":%s}}`, p.screen, p.calls, method, params))
	for {
		line := p.take(t)
		if line.Result == nil {
			continue
		}
		require.Equal(t, p.calls, line.Result.ID)
		if out != nil {
			require.NoError(t, json.Unmarshal(line.Result.Value, out), line.Result.Error)
		}
		return line.Result.Error
	}
}

const shopMain = `package main

func main() {
	checkout()
	refund()
}

func checkout() int { return total([]int{1, 2}) }

func refund() int { return -total([]int{3}) }

func total(prices []int) int {
	sum := 0
	for _, p := range prices {
		sum += p
	}
	return sum
}
`

func shop(t *testing.T) (dir string, write func(name, text string)) {
	t.Helper()
	dir = t.TempDir()
	write = func(name, text string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	}
	write("go.mod", "module shop\n\ngo 1.24\n")
	write("main.go", shopMain)
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "."},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "start"},
	} {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	return dir, write
}

func TestSessions_AReviewAsQuestionsAndAnswers(t *testing.T) {
	t.Parallel()
	dir, write := shop(t)
	taxed := `package main

func main() {
	checkout()
	refund()
}

func checkout() int { return total([]int{1, 2}) }

func refund() int { return -total([]int{3, 4}) }

func total(prices []int) int {
	sum := 0
	for _, p := range prices {
		sum += p
	}
	return sum * 2
}
`
	write("main.go", taxed)
	write("notes.txt", "é total\n")

	s := startSessions(t)
	folder, err := json.Marshal(dir)
	require.NoError(t, err)
	start := func(screen string) *reviewPage {
		s.send(t, fmt.Sprintf(`{"screen":%q,"review":{"person":"ana","folder":%s}}`, screen, folder))
		p := &reviewPage{sessions: s, screen: screen}
		p.wait(t, func() bool { return p.about == "ready" && len(p.outline.Paths) > 0 && p.seen != nil })
		return p
	}
	page := start("a")

	assert.Equal(t, []string{"total", "refund", "notes.txt"}, page.outline.stops(), "every change has a number, once")
	total, refund := page.outline.node(t, "total"), page.outline.node(t, "refund")
	callers := page.outline.Callers[total]
	require.Len(t, callers, 2)
	assert.Equal(t, []string{"checkout", "refund"}, []string{page.outline.Nodes[callers[0].Node].Short, page.outline.Nodes[callers[1].Node].Short})
	assert.Equal(t, []int{10}, callers[1].Lines)

	var names struct {
		Names map[string]struct{ Line, At, End int }
		Calls []struct {
			From, To      string
			Line, At, End int
		}
	}
	page.ask(t, "names", `{"path":"main.go"}`, &names)
	assert.Equal(t, 12, names.Names[total].Line)
	assert.Equal(t, 5, names.Names[total].At)
	require.NotEmpty(t, names.Calls)
	assert.Equal(t, 4, names.Calls[0].Line, "main calls checkout")
	assert.Equal(t, 1, names.Calls[0].At)

	type place struct {
		Path, Side string
		Line, At   int
		Library    bool
		Text       []string
	}
	var hover struct{ Text string }
	var found struct{ Places []place }
	page.ask(t, "hover", `{"path":"main.go","side":"head","line":4,"at":3}`, &hover)
	assert.Contains(t, hover.Text, "func checkout() int")
	page.ask(t, "definition", `{"path":"main.go","side":"head","line":4,"at":3}`, &found)
	assert.Equal(t, []place{{Path: "main.go", Side: "head", Line: 8, At: 5}}, found.Places)
	page.ask(t, "definition", `{"path":"main.go","side":"base","line":10,"at":29}`, &found)
	assert.Equal(t, []place{{Path: "main.go", Side: "base", Line: 12, At: 5}}, found.Places)
	assert.Contains(t, page.ask(t, "hover", `{"path":"notes.txt","side":"head","line":1,"at":0}`, nil), "no language")

	var lines struct {
		Lines []struct {
			K, T string
			S    [][2]int
			R    int
		}
	}
	page.ask(t, "lines", `{"path":"main.go"}`, &lines)
	var changed []string
	for _, l := range lines.Lines {
		if l.K != "same" {
			changed = append(changed, l.K+l.T)
		}
	}
	assert.Equal(t, []string{
		"delfunc refund() int { return -total([]int{3}) }", "addfunc refund() int { return -total([]int{3, 4}) }",
		"del\treturn sum", "add\treturn sum * 2",
	}, changed)
	assert.Contains(t, page.ask(t, "lines", `{"path":"gone.go"}`, nil), "gone.go")
	assert.Contains(t, page.ask(t, "nonsense", `{}`, nil), "doesn't know")

	assert.Equal(t, []string{"refund", "total"}, page.facts.Untested)
	require.Empty(t, page.ask(t, "why", `{"text":" the release waits on it "}`, nil))
	page.wait(t, func() bool { return page.facts.Why == "the release waits on it" })

	hunk := page.outline.Nodes[refund].Hunks[0]
	page.ask(t, "seen", `{"hunks":["`+hunk+`"],"seen":true}`, nil)
	page.wait(t, func() bool { return len(page.seen) == 1 })
	other := start("b")
	assert.Equal(t, []string{hunk}, other.seen, "another tab has it from the store")
	other.ask(t, "seen", `{"hunks":["`+hunk+`"],"seen":false}`, nil)
	page.wait(t, func() bool { return len(page.seen) == 0 })

	write("notes.txt", "changed while it is open\n")
	write("more.txt", "new\n")
	page.wait(t, func() bool { return len(page.outline.Stops) == 4 })
	assert.Equal(t, []string{"total", "refund", "more.txt", "notes.txt"}, page.outline.stops())
	assert.Equal(t, "ready", page.about)

	require.Empty(t, page.ask(t, "settings", `{"files":["*.txt"]}`, nil))
	page.wait(t, func() bool { return len(page.outline.Stops) == 2 })
	assert.Equal(t, []string{"total", "refund"}, page.outline.stops(), "the files they leave out go at once")

	write("total.go", "package main\n\nfunc Total() int { return total(nil) }\n")
	page.wait(t, func() bool { return len(page.facts.API) > 0 })
	added := page.facts.API[0]
	assert.Equal(t, []any{"added", "Total", "total.go", 3}, []any{added.Change, added.Subject, added.Path, added.Line})
}
