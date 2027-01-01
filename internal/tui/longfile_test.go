package tui_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/tui"
)

// longFileLines is how long the benchmark's file is: as long as the
// longest files a review usually has, pathview.go among them.
const longFileLines = 2000

// longFileServer answers like trail-server for one review of one Go file
// of longFileLines lines with a change every 40 lines, and one path through
// the function F in its middle into G and H, which F calls on line 1000
// and G again on line 1010, and the unchanged C, which F calls on line 1005
// and which calls G too.
func longFileServer(t testing.TB, in io.Reader, out io.WriteCloser) {
	t.Helper()
	defer func() { assert.NoError(t, out.Close()) }()
	var oldLines, newLines []string
	var rows []protocol.DiffRow
	var oldCh, newCh []protocol.LineChange
	for i := 1; i <= longFileLines; i++ {
		line := fmt.Sprintf("\tsum += item%d", i)
		oldLines, newLines = append(oldLines, line), append(newLines, line)
		rows = append(rows, protocol.DiffRow{Old: i, New: i})
		if i%40 == 0 {
			newLines[i-1] = line + " * 2"
			oldCh = append(oldCh, protocol.LineChange{Line: i, Spans: []protocol.ByteRange{{1, 4}}})
			newCh = append(newCh, protocol.LineChange{Line: i, Spans: []protocol.ByteRange{{len(line), len(line) + 4}}})
		}
	}
	// F calls H then G on line 1000, and G again on line 1010.
	newLines[999] = "\tsum += H(G(item1000)) * 2"
	newLines[1009] = "\tsum += G(item1010)"
	diff, err := json.Marshal(protocol.FileDiffResult{Engine: protocol.EngineDifftastic, OldLines: oldLines, NewLines: newLines,
		Rows: rows, OldChanges: oldCh, NewChanges: newCh})
	require.NoError(t, err)
	node := `{"id":"go:big.F","short":"F","package":"big","kind":"function","status":"changed","path":"big.go","lines":[980,1020],"baseLines":[980,1020],"hunks":["h1"],"test":false},` +
		`{"id":"go:big.G","short":"G","package":"big","kind":"function","status":"changed","path":"big.go","lines":[1030,1050],"baseLines":[1030,1050],"hunks":["h2"],"test":false},` +
		`{"id":"go:big.H","short":"H","package":"big","kind":"function","status":"changed","path":"big.go","lines":[1070,1090],"baseLines":[1070,1090],"hunks":["h3"],"test":false},` +
		`{"id":"go:big.C","short":"C","package":"big","kind":"function","status":"context","path":"big.go","lines":[1100,1110],"hunks":[],"test":false}`
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		var req struct {
			ID     int64  `json:"id"`
			Method string `json:"method"`
			Params struct{ Line, Column int }
		}
		if !assert.NoError(t, json.Unmarshal(lines.Bytes(), &req)) {
			return
		}
		switch req.Method {
		case "initialize":
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"1.0","server":{"name":"fake","version":"0"},"languages":[]}}`, req.ID))
		case "review/open":
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"review":"r1","commits":{"base":"b","head":"h","mergeBase":"m"},`+
				`"files":[{"path":"big.go","status":"modified","binary":false,"hunks":["h1","h2","h3"],"language":"go","test":false}],`+
				`"hunks":[{"id":"h1","path":"big.go","old":{"start":1000,"count":1},"new":{"start":1000,"count":1}},`+
				`{"id":"h2","path":"big.go","old":{"start":1040,"count":1},"new":{"start":1040,"count":1}},`+
				`{"id":"h3","path":"big.go","old":{"start":1080,"count":1},"new":{"start":1080,"count":1}}],"nodes":[%s],"ignored":[]}}`, req.ID, node))
			reply(t, out, `{"jsonrpc":"2.0","method":"review/paths","params":{"review":"r1","final":true,"nodes":[],`+
				`"paths":[{"id":"p1","entries":["go:big.F"],"changes":["go:big.F","go:big.G","go:big.H"],`+
				`"rows":[{"node":"go:big.F","depth":0,"join":false},{"node":"go:big.C","depth":1,"join":false},{"node":"go:big.G","depth":2,"join":false},{"node":"go:big.H","depth":1,"join":false}],`+
				`"edges":[{"from":"go:big.F","to":"go:big.G","kind":"call","lines":[1000,1010],"status":"added"},`+
				`{"from":"go:big.F","to":"go:big.H","kind":"call","lines":[1000],"status":"added"},`+
				`{"from":"go:big.F","to":"go:big.C","kind":"call","lines":[1005],"status":"unchanged"},`+
				`{"from":"go:big.C","to":"go:big.G","kind":"call","lines":[1105],"status":"unchanged"}],"truncated":false,"tests":[],"untested":[]}]}}`)
		case "review/fileDiff":
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, req.ID, diff))
		case "review/hover":
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"text":"**asked about** %d:%d"}}`, req.ID, req.Params.Line, req.Params.Column))
		case "review/definition":
			place := `{"path":"big.go","outside":false,"line":1032,"column":1}`
			if req.Params.Column != len("\tsum += H(") {
				place = `{"path":"lib/lib.go","outside":true,"line":2,"column":5,"text":["package lib","func Item()"]}`
			}
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"places":[%s]}}`, req.ID, place))
		default:
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{}}`, req.ID))
		}
	}
}

// openLongFile opens the long file's only path in a real app against
// longFileServer, presses keys, and hands back the app once it has drawn
// them.
func openLongFile(b testing.TB, review config.Review, keys ...tea.KeyMsg) tea.Model {
	b.Helper()
	return openLongFileWith(b, tui.Options{Config: config.Config{Review: review}}, keys...)
}

// openLongFileAt is openLongFile with the config read from and saved to path.
func openLongFileAt(b testing.TB, path string, keys ...tea.KeyMsg) tea.Model {
	b.Helper()
	cfg, err := config.Load(path)
	require.NoError(b, err)
	return openLongFileWith(b, tui.Options{Config: cfg, ConfigPath: path}, keys...)
}

func openLongFileWith(b testing.TB, opts tui.Options, keys ...tea.KeyMsg) tea.Model {
	b.Helper()
	return openLongFileUntil(b, opts, "", keys...)
}

// openLongFileUntil is openLongFileWith that waits for until on screen after
// the keys, for what the server answers after they're sent.
func openLongFileUntil(b testing.TB, opts tui.Options, until string, keys ...tea.KeyMsg) tea.Model {
	b.Helper()
	toServer, fromApp := io.Pipe()
	toApp, fromServer := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		longFileServer(b, toServer, fromServer)
	}()
	opts.Theme, opts.Version = themeNamed(b, "solarized-dark"), "test"
	opts.Review = &tui.Review{Repo: "/src/big", Base: "main", Head: "feature"}
	app := tui.New(context.Background(), toApp, fromApp, opts)
	b.Cleanup(func() {
		assert.NoError(b, app.Close())
		wg.Wait()
	})
	tm := teatest.NewTestModel(b, app, teatest.WithInitialTermSize(160, 50))
	waitForText(b, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(b, tm, "F  big.go · difftastic")
	for _, k := range keys {
		tm.Send(k)
	}
	if until != "" {
		waitForText(b, tm, until)
	}
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlC})
	return tm.FinalModel(b, teatest.WithFinalTimeout(waitFor))
}

// A step's changed tokens are red and green, its changed lines tinted only
// when review.line_tint asks for it, and the code outside its function fades
// into the background, as in the Neovim plugin.
func TestPathView_DiffColours(t *testing.T) {
	t.Parallel()
	const (
		addLine = "48;2;15;58;46"   // solarized-dark add-soft
		delLine = "48;2;58;34;40"   // solarized-dark del-soft
		added   = "38;2;65;186;81"  // solarized-dark add-text
		faded   = "38;2;69;100;107" // solarized-dark dim-text
	)
	on := true
	for _, layout := range []config.Layout{config.LayoutUnified, config.LayoutSideBySide} {
		tests := []struct {
			name   string
			review config.Review
			tinted bool
		}{
			{name: "untinted by default", review: config.Review{Layout: layout}},
			{name: "tinted when asked", review: config.Review{Layout: layout, LineTint: &on}, tinted: true},
		}
		for _, tt := range tests {
			t.Run(string(layout)+"/"+tt.name, func(t *testing.T) {
				t.Parallel()
				// The cursor's own colour shows over the line it is on.
				view := openLongFile(t, tt.review, runes("k")).View()

				assert.Contains(t, view, added, "added tokens")
				assert.Contains(t, view, faded, "code outside the function")
				if tt.tinted {
					assert.Contains(t, view, delLine, "deleted lines")
					assert.Contains(t, view, addLine, "added lines")
				} else {
					assert.NotContains(t, view, delLine, "deleted lines")
					assert.NotContains(t, view, addLine, "added lines")
				}
			})
		}
	}
}

// Drawing a step of a long file stays well under a frame in both layouts:
// the side-by-side view once paired every line of the file each frame,
// 32ms here; now about 1.6ms. A wall-clock threshold in a test would
// flake under -race, which is how the tests run, so this stays a benchmark:
// go test -run XXX -bench PathView_LongFile ./internal/tui/
func BenchmarkPathView_LongFile(b *testing.B) {
	for _, layout := range []config.Layout{config.LayoutUnified, config.LayoutSideBySide} {
		b.Run(string(layout), func(b *testing.B) {
			app := openLongFile(b, config.Review{Layout: layout})
			view := app.View()
			require.Contains(b, view, "* 2", "the step's change is on screen")
			for b.Loop() {
				_ = app.View()
			}
		})
	}
}

// < and > narrow and widen the review's sidebar two columns at a time, = puts
// it back, and config.toml keeps the width for the next review.
func TestPathView_ResizeSidebar(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		keys  []tea.KeyMsg
		saved int
	}{
		{name: "wider", keys: []tea.KeyMsg{runes(">"), runes(">")}, saved: 44},
		{name: "narrower", keys: []tea.KeyMsg{runes("<")}, saved: 38},
		{name: "never narrower than a section name", keys: slices.Repeat([]tea.KeyMsg{runes("<")}, 20), saved: 24},
		{name: "never leaving the diff under 80 columns", keys: slices.Repeat([]tea.KeyMsg{runes(">")}, 40), saved: 79},
		{name: "= puts it back", keys: []tea.KeyMsg{runes(">"), runes("=")}, saved: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "config.toml")
			require.NoError(t, config.Save(path, config.Config{}))

			view := ansi.Strip(openLongFileAt(t, path, tt.keys...).View())

			got, err := config.Load(path)
			require.NoError(t, err)
			assert.Equal(t, tt.saved, got.Review.SidebarWidth)
			wantW := tt.saved
			if wantW == 0 {
				wantW = 40
			}
			top := strings.Split(view, "\n")[1]
			at := strings.Index(top, "┏")
			require.GreaterOrEqual(t, at, 0, "the diff box's corner in %q", top)
			assert.Equal(t, wantW+1, utf8.RuneCountInString(top[:at]), "the diff box starts after the sidebar and a gap: %q", top)
		})
	}
}

// |h, |k and |j put the rail on the left, above the code or under it. Each
// layout has a place of its own, which config.toml keeps.
func TestPathView_PutPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		keys string
		want string
	}{
		{name: "unified starts on the left", want: "left"},
		{name: "on top", keys: "|k", want: "top"},
		{name: "at the bottom", keys: "|j", want: "bottom"},
		{name: "back to the left", keys: "|j|h", want: "left"},
		{name: "side by side starts on top", keys: "t", want: "top"},
		{name: "side by side has its own place", keys: "t|jt", want: "left"},
		{name: "a place brings a hidden rail back", keys: `\|k`, want: "top"},
		{name: "hidden in one layout only", keys: `\t`, want: "top"},
		{name: "hidden", keys: `t\`, want: "hidden"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "config.toml")
			require.NoError(t, config.Save(path, config.Config{}))
			var keys []tea.KeyMsg
			for _, k := range tt.keys {
				keys = append(keys, runes(string(k)))
			}

			view := ansi.Strip(openLongFileAt(t, path, keys...).View())

			lines := strings.Split(view, "\n")
			assert.Equal(t, tt.want, railPlace(lines), view)
			if strings.HasPrefix(tt.keys, "|") {
				again := strings.Split(ansi.Strip(openLongFileAt(t, path).View()), "\n")
				assert.Equal(t, tt.want, railPlace(again), "the next review opens the same way")
			}
		})
	}
}

// railPlace is where the rail's box is among the lines of the screen.
func railPlace(lines []string) string {
	at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "─ review ") || strings.Contains(l, "━ review ") })
	switch {
	case at < 0:
		return "hidden"
	case strings.Contains(lines[at], "╮") && strings.Contains(lines[at], "┏"):
		return "left"
	case at < 3:
		return "top"
	}
	return "bottom"
}

// The function being reviewed marks the calls ]] enters: each call into a
// step of the path underlined, the cursor's line naming them in the order
// they are made, ]] for the first and 2]] for the second, and ]s the next
// change, G, where F calls it.
func TestPathView_EnterHints(t *testing.T) {
	t.Parallel()
	off := false
	tests := []struct {
		name    string
		review  config.Review
		keys    []tea.KeyMsg
		want    []string
		notWant []string
	}{
		{name: "the calls on the cursor's line", keys: []tea.KeyMsg{runes("j")}, want: []string{"]] H  ]s G"}, notWant: []string{"]c", "[c", "[s", "[[", "↓", "↑", "◂"}},
		{name: "the next step where it is called", want: []string{"]s G"}},
		{name: "a call to what did not change", keys: []tea.KeyMsg{runes("6"), runes("j")}, want: []string{"]] C"}, notWant: []string{"]s C"}},
		{name: "one call on the line", keys: []tea.KeyMsg{runes("1"), runes("1"), runes("j")}, want: []string{"]] G"}, notWant: []string{"2]]"}},
		{name: "off in settings", review: config.Review{JumpHints: &off}, keys: []tea.KeyMsg{runes("j")}, notWant: []string{"]] H", "]s G"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			view := ansi.Strip(openLongFile(t, tt.review, tt.keys...).View())
			// The diff's rows, without its title and the keys under it.
			diff := view[strings.Index(view, "┏"):strings.Index(view, "┗")]

			for _, w := range tt.want {
				assert.Contains(t, diff, w)
			}
			for _, w := range tt.notWant {
				assert.NotContains(t, diff, w)
			}
		})
	}
}

// Each call ]] enters has its function's name underlined in the code.
func TestPathView_CallsUnderlined(t *testing.T) {
	t.Parallel()
	view := openLongFile(t, config.Review{}).View()

	assert.Regexp(t, `\x1b\[4;[0-9;]*mG\x1b\[0m\x1b\[[0-9;]*m\(item1010\)`, view, "G on line 1010, underlined")
}

// ]] enters the cursor's line's first call, 2]] its second; on a line without
// one it goes down to the next call, and past the line's calls it says how
// many there are.
func TestPathView_Follow(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		keys []tea.KeyMsg
		want string
	}{
		{name: "the first call", keys: []tea.KeyMsg{runes("j"), runes("]"), runes("]")}, want: "F › H"},
		{name: "the second call", keys: []tea.KeyMsg{runes("j"), runes("2"), runes("]"), runes("]")}, want: "F › G"},
		{name: "past the line's calls", keys: []tea.KeyMsg{runes("j"), runes("3"), runes("]"), runes("]")}, want: "this line makes 2 calls into the path"},
		{name: "down to the next call", keys: []tea.KeyMsg{runes("k"), runes("]"), runes("]")}, want: "]] H  ]s G"},
		{name: "then into it", keys: []tea.KeyMsg{runes("k"), runes("]"), runes("]"), runes("]"), runes("]")}, want: "F › H"},
		{name: "and back out to the line it came from", keys: []tea.KeyMsg{runes("j"), runes("2"), runes("]"), runes("]"), runes("["), runes("[")}, want: "]] H  ]s G"},
		{name: "out to the caller the tree shows", keys: []tea.KeyMsg{runes("]"), runes("s"), runes("["), runes("[")}, want: "F › C "},
		{name: "out to the second caller", keys: []tea.KeyMsg{runes("]"), runes("s"), runes("2"), runes("["), runes("[")}, want: "┏━ F "},
		{name: "where the path starts", keys: []tea.KeyMsg{runes("["), runes("[")}, want: "F is where this path starts"},
		{name: "no call below", keys: []tea.KeyMsg{runes("G"), runes("]"), runes("]")}, want: "no call into the path below"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			view := ansi.Strip(openLongFile(t, config.Review{}, tt.keys...).View())

			assert.Contains(t, view, tt.want)
		})
	}
}

// The graph's tree takes a column a level, the branch against the function's
// mark; the route from the path's entry to the current step is in the info
// colour, and a function the change didn't touch fades like code outside the
// step.
// The cursor stands on a word of its line, which K says more about and gd goes
// to: in the review when it's there, over it when it's in a library.
func TestPathView_LooksUpTheNameAtTheCursor(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, until, want string
		keys              []tea.KeyMsg
	}{
		{name: "the first name of the line", keys: []tea.KeyMsg{runes("j"), runes("K")}, until: "asked about 1000:1", want: "┏━ sum ━"},
		{name: "by its names", keys: []tea.KeyMsg{runes("j"), runes("3"), runes("w"), runes("K")}, until: "asked about 1000:10", want: "┏━ G ━"},
		{name: "back one", keys: []tea.KeyMsg{runes("j"), runes("$"), runes("b"), runes("b"), runes("K")}, until: "asked about 1000:10", want: "┏━ G ━"},
		{name: "a character at a time", keys: []tea.KeyMsg{runes("j"), runes("9"), runes("l"), runes("K")}, until: "asked about 1000:10", want: "┏━ G ━"},
		{name: "declared in the review", keys: []tea.KeyMsg{runes("j"), runes("3"), runes("w"), runes("gd")}, until: "G  big.go", want: "sum += item1032"},
		{name: "declared in a library", keys: []tea.KeyMsg{runes("j"), runes("3"), runes("w"), runes("w"), runes("gd")}, until: "func Item()", want: "┏━ lib/lib.go ━"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := ansi.Strip(openLongFileUntil(t, tui.Options{}, tt.until, tt.keys...).View())

			assert.Contains(t, view, tt.want)
		})
	}
}

func TestPathView_GraphTree(t *testing.T) {
	t.Parallel()
	const (
		info  = "38;2;58;155;224;" // solarized-dark info
		faded = "38;2;69;100;107;" // solarized-dark dim-text
	)
	branch := func(colour, glyph string) *regexp.Regexp {
		return regexp.MustCompile(`\x1b\[` + colour + `[0-9;]*m` + glyph)
	}
	tests := []struct {
		name string
		keys []tea.KeyMsg
		// onRoute says, for C's, G's and H's rows, whether its branch is on
		// the route.
		onRoute [3]bool
	}{
		{name: "on the entry"},
		{name: "two levels down", keys: []tea.KeyMsg{runes("]"), runes("s")}, onRoute: [3]bool{true, true, false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			lines := strings.Split(openLongFile(t, config.Review{}, tt.keys...).View(), "\n")
			top := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(ansi.Strip(l), "paths (1)") })
			require.NotEqual(t, -1, top)
			rows := map[string]string{"C": lines[top+3], "G": lines[top+4], "H": lines[top+5]}

			assert.Regexp(t, `├. C`, ansi.Strip(rows["C"]))
			assert.Regexp(t, `│└. G`, ansi.Strip(rows["G"]))
			assert.Regexp(t, `└. H`, ansi.Strip(rows["H"]))
			assert.Regexp(t, `\x1b\[`+faded+`[0-9;]*mC\x1b`, rows["C"], "C, unchanged, fades")
			for i, glyph := range []struct{ row, glyph string }{{"C", "├"}, {"G", "└"}, {"H", "└"}} {
				on := branch(info, glyph.glyph).MatchString(rows[glyph.row])
				assert.Equal(t, tt.onRoute[i], on, "%s's %s on the route", glyph.row, glyph.glyph)
			}
		})
	}
}

// Scrolling past the bottom of the diff box keeps the cursor on screen in
// both layouts: bodyHeight used to be one row taller than the box, letting
// side-by-side step off the bottom and forcing unified to redraw twice.
func TestPathView_ScrollKeepsCursorVisible(t *testing.T) {
	t.Parallel()
	const cursorBg = "48;2;7;54;65" // solarized-dark panel
	for _, layout := range []config.Layout{config.LayoutUnified, config.LayoutSideBySide} {
		t.Run(string(layout), func(t *testing.T) {
			t.Parallel()
			model := openLongFile(t, config.Review{Layout: layout})
			for step := range 50 {
				model, _ = model.Update(runes("j"))
				view := model.View()
				diff := view[strings.Index(view, "┏"):strings.Index(view, "┗")]
				require.Contains(t, diff, cursorBg, "cursor visible after %d down steps", step+1)
			}
		})
	}
}

func BenchmarkPathView_Scroll(b *testing.B) {
	for _, layout := range []config.Layout{config.LayoutUnified, config.LayoutSideBySide} {
		b.Run(string(layout), func(b *testing.B) {
			model := openLongFile(b, config.Review{Layout: layout})
			down := runes("j")
			up := runes("k")
			dir := down
			n := 0
			for b.Loop() {
				model, _ = model.Update(dir)
				_ = model.View()
				n++
				if n%200 == 0 {
					if dir.String() == "j" {
						dir = up
					} else {
						dir = down
					}
				}
			}
		})
	}
}

// Across narrow (70) and wide (100, 120, 160) windows, no line exceeds the
// window width, and under 80 columns one box shows at a time (ADR 0021).
func TestWorkbench_Widths(t *testing.T) {
	t.Parallel()
	for _, w := range []int{70, 100, 120, 160} {
		t.Run(fmt.Sprintf("%d_cols", w), func(t *testing.T) {
			t.Parallel()
			model := openLongFile(t, config.Review{})
			model, _ = model.Update(tea.WindowSizeMsg{Width: w, Height: 40})
			diffView := model.View()
			for i, line := range strings.Split(diffView, "\n") {
				assert.LessOrEqual(t, lipgloss.Width(line), w, "diff row %d at width %d", i, w)
			}
			plain := ansi.Strip(diffView)
			if w < 80 {
				assert.NotContains(t, plain, "paths (1)", "under 80 columns only the focused diff box shows")
			} else {
				assert.Contains(t, plain, "paths (1)", "from 80 columns the rail sits beside the diff")
			}

			// Return focus to the rail and check overview too.
			model, _ = model.Update(runes("-"))
			model, _ = model.Update(runes("g"))
			model, _ = model.Update(runes("g"))
			ovView := model.View()
			for i, line := range strings.Split(ovView, "\n") {
				assert.LessOrEqual(t, lipgloss.Width(line), w, "overview row %d at width %d", i, w)
			}
		})
	}
}

// esc in the diff peels one layer at a time: the selection, then the diff;
// - and q leave the diff at once, and never quit.
func TestPathView_BackLayers(t *testing.T) {
	t.Parallel()
	esc := tea.KeyMsg{Type: tea.KeyEsc}
	tests := []struct {
		name string
		keys []tea.KeyMsg
		want string
	}{
		{name: "esc cancels a selection and stays in the diff", keys: []tea.KeyMsg{runes("V"), runes("j"), esc}, want: " diff  "},
		{name: "a second esc focuses the rail", keys: []tea.KeyMsg{runes("V"), esc, esc}, want: " review  "},
		{name: "q leaves the selection and the diff at once", keys: []tea.KeyMsg{runes("V"), runes("q")}, want: " review  "},
		{name: "- leaves the diff", keys: []tea.KeyMsg{runes("-")}, want: " review  "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			lines := strings.Split(ansi.Strip(openLongFile(t, config.Review{}, tt.keys...).View()), "\n")

			assert.True(t, strings.HasPrefix(lines[len(lines)-1], tt.want), lines[len(lines)-1])
		})
	}
}

func TestPathView_EdgeSaysEscRail(t *testing.T) {
	t.Parallel()
	view := ansi.Strip(openLongFile(t, config.Review{}).View())

	assert.Contains(t, view, "· esc rail ━")
	assert.NotContains(t, view, "\\ rail")
}

func TestPathView_BreadcrumbNamesTheStepAndThisLine(t *testing.T) {
	t.Parallel()
	header := func(keys ...tea.KeyMsg) string {
		return strings.SplitN(ansi.Strip(openLongFile(t, config.Review{}, keys...).View()), "\n", 2)[0]
	}

	assert.Regexp(t, `› change 1/\d+ *$`, header(runes("1"), runes("j")))
	assert.Regexp(t, `› change 2/\d+ *$`, header(runes("]"), runes("s")))
}

// ? draws the keys over the screen, the focused box's first, then the
// screen's other boxes and the keys that work everywhere.
func TestPathView_KeysOverlay(t *testing.T) {
	t.Parallel()
	view := ansi.Strip(openLongFile(t, config.Review{}, runes("?")).View())

	assert.Contains(t, view, "┏━ keys · diff ━")
	assert.Regexp(t, `┃ diff +┃`, view, "the focused box's keys come first")
	assert.Regexp(t, `]s \[s +next and previous change`, view)
	assert.Regexp(t, `ce cd +edit or delete your comment`, view)
	assert.Contains(t, strings.Split(view, "\n")[1], "┏━ F", "the screen stays drawn around the overlay")
	assert.Contains(t, view, "j k scroll · / filter · esc close")
}

func TestPathView_KeysOverlayFilter(t *testing.T) {
	t.Parallel()
	view := ansi.Strip(openLongFile(t, config.Review{}, runes("?"), runes("/"), runes("quit"), tea.KeyMsg{Type: tea.KeyEnter}).View())

	assert.Regexp(t, `┃ everywhere +┃`, view)
	assert.Contains(t, view, "quit from anywhere")
	assert.NotContains(t, view, "next and previous step")
}

// esc closes every popup, from normal mode when it has a text box, and each one is a box with its keys in its bottom
// edge.
func TestPathView_Popups(t *testing.T) {
	t.Parallel()
	esc := tea.KeyMsg{Type: tea.KeyEsc}
	tests := []struct {
		name  string
		open  []tea.KeyMsg
		title string
		keys  string
		// async popups open after the server answers, so the test waits for
		// them, and they come too late for an esc sent at once;
		// TestReview_CommentAndSend closes one with esc.
		async bool
	}{
		{name: "text", open: []tea.KeyMsg{runes("K")}, title: "┏━ sum ━", keys: "j k scroll · esc close", async: true},
		{name: "search", open: []tea.KeyMsg{runes("/")}, title: "┏━ search", keys: "⏎ find · esc normal"},
		{name: "find", open: []tea.KeyMsg{{Type: tea.KeyCtrlP}}, title: "┏━ find a changed function", keys: "⏎ open · esc normal"},
		{name: "compose", open: []tea.KeyMsg{runes("cc")}, title: "comment · big.go:1000 ━", keys: "ctrl+s save · esc normal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			until := ""
			if tt.async {
				until = tt.keys
			}
			open := ansi.Strip(openLongFileUntil(t, tui.Options{}, until, tt.open...).View())
			closed := ansi.Strip(openLongFile(t, config.Review{}, append(tt.open, esc, esc)...).View())

			assert.Contains(t, open, tt.title)
			assert.Contains(t, open, tt.keys+" ━")
			if !tt.async {
				assert.NotContains(t, closed, tt.title)
			}
		})
	}
}
