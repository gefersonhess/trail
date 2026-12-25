package vim_test

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/tui/vim"
)

// press types keys: <esc>, <cr> and the like by name, the rest one rune at
// a time.
func press(e *vim.Editor, keys string) {
	named := map[string]tea.KeyType{
		"esc": tea.KeyEsc, "cr": tea.KeyEnter, "bs": tea.KeyBackspace, "c-r": tea.KeyCtrlR,
		"c-t": tea.KeyCtrlT, "c-w": tea.KeyCtrlW, "c-u": tea.KeyCtrlU, "up": tea.KeyUp, "left": tea.KeyLeft,
	}
	for keys != "" {
		if strings.HasPrefix(keys, "<") {
			if name, rest, ok := strings.Cut(keys[1:], ">"); ok {
				if k, ok := named[name]; ok {
					e.Key(tea.KeyMsg{Type: k})
					keys = rest
					continue
				}
			}
		}
		r := []rune(keys)[0]
		e.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		keys = keys[len(string(r)):]
	}
}

func TestEditor_Keys(t *testing.T) {
	t.Parallel()
	// Every case starts in normal mode at the top. | in want is the cursor.
	tests := []struct {
		name, text, keys, want string
	}{
		{"i", "abc", "lix", "ax|bc"},
		{"a", "abc", "ax", "ax|bc"},
		{"I goes to the indent", "  abc", "$Ix", "  x|abc"},
		{"A", "abc", "Ax", "abcx|"},
		{"o", "a\nb", "ox", "a\nx|\nb"},
		{"O", "a\nb", "jOx", "a\nx|\nb"},
		{"esc steps back onto a character", "", "iabc<esc>", "ab|c"},
		{"x", "abc", "x", "|bc"},
		{"3x", "abcd", "3x", "|d"},
		{"x at the end steps back", "abc", "$x", "a|b"},
		{"x on an empty line", "", "x", "|"},
		{"dd", "a\nb\nc", "jdd", "a\n|c"},
		{"3dd", "a\nb\nc\nd", "3dd", "|d"},
		{"dd past the end", "a\nb", "j5dd", "|a"},
		{"dd on the only line", "abc", "dd", "|"},
		{"dd p moves a line down", "a\nb", "ddp", "b\n|a"},
		{"yy p", "a\nb", "yyp", "a\n|a\nb"},
		{"yy P", "a\nb", "jyyP", "a\n|b\nb"},
		{"yy 2p", "a", "yy2p", "a\n|a\na"},
		{"p with nothing yanked", "a", "p", "|a"},
		{"dw", "one two", "dw", "|two"},
		{"d2w", "one two three", "d2w", "|three"},
		{"2dw", "one two three", "2dw", "|three"},
		{"dw keeps the line break", "one two\nthree", "wdw", "one| \nthree"},
		{"dw before an indented line", "one\n  two", "dw", "|\n  two"},
		{"dw stops at punctuation", "a.b", "dw", "|.b"},
		{"de", "one two", "de", "| two"},
		{"db", "one two", "wdb", "|two"},
		{"d$ and p", "one two", "wDp", "one tw|o"},
		{"d0", "one two", "wd0", "|two"},
		{"dG", "a\nb\nc", "jdG", "|a"},
		{"dgg", "a\nb\nc", "jdgg", "|c"},
		{"dj", "a\nb\nc", "dj", "|c"},
		{"dj on the last line", "a\nb", "jdj", "a\n|b"},
		{"dk", "a\nb\nc", "jdk", "|c"},
		{"cw leaves the space", "one two", "cwx", "x| two"},
		{"c2w", "one two three", "c2wx", "x| three"},
		{"cw on a one-letter word", "a b", "cwx", "x| b"},
		{"cc", "a\nb\nc", "jccx", "a\nx|\nc"},
		{"C", "one two", "wCx", "one x|"},
		{"yw P", "one two", "ywP", "one| one two"},
		{"y on the last lines keeps the cursor column", "abc", "llyy", "ab|c"},
		{"u takes back a whole insert", "a", "Abc<esc>u", "|a"},
		{"u after cw", "one two", "cwx<esc>u", "|one two"},
		{"u u ctrl+r", "a\nb\nc", "dddduu<c-r>", "|b\nc"},
		{"a new change forgets the redo", "abc", "xux<c-r>", "|bc"},
		{"u with nothing to undo", "a", "u", "|a"},
		{"w", "one two\n\nthree", "ww", "one two\n|\nthree"},
		{"b", "one two\nthree", "jb", "one |two\nthree"},
		{"e", "one two", "ee", "one tw|o"},
		{"e on the last word", "one", "eee", "on|e"},
		{"0 after a count is a digit", strings.Repeat("a", 12), "10l", strings.Repeat("a", 10) + "|aa"},
		{"^", "  a b", "$^", "  |a b"},
		{"j keeps the column past a short line", "abc\n\nabc", "lljj", "abc\n\nab|c"},
		{"$ then j stays at the end", "a\nabc", "$j", "a\nab|c"},
		{"2G", "a\nb\nc", "2G", "a\n|b\nc"},
		{"v d", "abcd", "lvld", "a|d"},
		{"v backwards", "abcd", "$vhd", "a|b"},
		{"v across lines", "abc\ndef", "lvjd", "a|f"},
		{"v c", "abcd", "vlcx", "x|cd"},
		{"v y p", "ab cd", "vly$p", "ab cda|b"},
		{"V d", "a\nb\nc", "Vjd", "|c"},
		{"V c", "a\nb\nc", "Vjcx", "x|\nc"},
		{"V y P", "a\nb", "VyjP", "a\n|a\nb"},
		{"v V switches", "abc\nd", "lvVd", "|d"},
		{"v esc", "abc", "vl<esc>x", "a|c"},
		{"esc drops a half-typed command", "a\nb", "d<esc>d", "|a\nb"},
		{"an unknown motion drops the operator", "abc", "dzx", "|bc"},
		{"insert: enter and backspace join", "ab", "a<cr><bs>x", "ax|b"},
		{"insert: ctrl+w", "one two", "A<c-w>x", "one x|"},
		{"insert: ctrl+u", "one two", "A<c-u>x", "x|"},
		{"accents and emoji are one character", "é🙂x", "lx", "é|x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := vim.New(tt.text)
			press(e, "<esc>gg0")
			press(e, tt.keys)
			mode := e.Mode()
			e.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("|"), Paste: true})
			assert.Equal(t, tt.want, e.Value(), "in %s", mode)
		})
	}
}

func TestEditor_StartsWhereYouType(t *testing.T) {
	t.Parallel()
	assert.Equal(t, vim.Insert, vim.New("").Mode())
	assert.Equal(t, vim.Insert, vim.NewLine("old filter").Mode())

	written := vim.New("written")
	written.Edit()
	assert.Equal(t, vim.Normal, written.Mode())
	assert.False(t, written.Changed())
	press(written, "x")
	assert.True(t, written.Changed())
	press(written, "u")
	assert.False(t, written.Changed(), "undone, the text is what it was")

	empty := vim.New("")
	empty.Edit()
	assert.Equal(t, vim.Insert, empty.Mode(), "there is nothing to edit yet")
}

func TestEditor_LeavesKeysToTheCaller(t *testing.T) {
	t.Parallel()
	esc, enter := tea.KeyMsg{Type: tea.KeyEsc}, tea.KeyMsg{Type: tea.KeyEnter}
	key := func(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

	line := vim.NewLine("abc")
	assert.False(t, line.Key(enter), "enter submits a line")
	assert.True(t, line.Key(key("q")), "q is a letter while typing")
	assert.True(t, line.Key(esc))
	for _, k := range []tea.KeyMsg{esc, enter, key("q"), key("j"), key("k")} {
		assert.False(t, line.Key(k), "%s in normal mode", k)
	}
	assert.True(t, line.Key(key("d")))
	assert.Equal(t, "d", line.Pending())
	assert.True(t, line.Key(esc), "esc drops the d before it closes anything")
	assert.Empty(t, line.Pending())

	text := vim.New("a")
	assert.True(t, text.Key(enter), "enter breaks the line")
	assert.False(t, text.Key(tea.KeyMsg{Type: tea.KeyCtrlS}))
}

func TestEditor_OneLineStaysOneLine(t *testing.T) {
	t.Parallel()
	e := vim.NewLine("ab")
	e.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c\nd"), Paste: true})
	press(e, "<esc>yypox")
	assert.NotContains(t, e.Value(), "\n")
	press(e, "dd")
	assert.Empty(t, e.Value())
}

func TestEditor_PasteIsNeverCommands(t *testing.T) {
	t.Parallel()
	e := vim.New("ab")
	e.Edit()
	press(e, "0")
	e.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("dd\r\n\tx\x1b"), Paste: true})
	assert.Equal(t, "dd\n\txab", e.Value())
	assert.Equal(t, vim.Normal, e.Mode())
	press(e, "u")
	assert.Equal(t, "ab", e.Value())
}

func TestEditor_View(t *testing.T) {
	t.Parallel()
	view := func(e *vim.Editor, w, h int) []string {
		rows := e.View(w, h, vim.Styles{})
		for i, r := range rows {
			require.LessOrEqual(t, lipgloss.Width(r), w)
			rows[i] = strings.TrimRight(ansi.Strip(r), " ")
		}
		return rows
	}
	assert.Equal(t, []string{"one two", "three", ""}, view(vim.New("one two three"), 10, 3), "wraps at a space")
	assert.Equal(t, []string{"aa bb", "cc dd", "ee"}, view(vim.New("aa bb cc dd ee"), 7, 3), "every row wraps at the same width")
	assert.Equal(t, []string{"abcde", "fgh"}, view(vim.New("abcdefgh"), 6, 2), "wraps a long word")
	assert.Equal(t, []string{"c", "d"}, view(vim.New("a\nb\nc\nd"), 10, 2), "scrolls to the cursor")
	assert.Equal(t, []string{"efgh"}, view(vim.NewLine("abcdefgh"), 5, 1), "a line scrolls sideways")
	assert.Equal(t, []string{"日本", "語"}, view(vim.New("日本語"), 5, 2), "wide characters take two cells")

	empty := vim.New("")
	empty.Placeholder = "write here"
	assert.Equal(t, []string{"write here", ""}, view(empty, 20, 2))
}

func FuzzEditor(f *testing.F) {
	f.Add("one two\n\nthree", "wdwjp3ddu")
	f.Add("", "ixyz")
	f.Add("a", "Vjcvv$x")
	f.Fuzz(func(t *testing.T, text, keys string) {
		for _, e := range []*vim.Editor{vim.New(text), vim.NewLine(text)} {
			e.Edit()
			for i, r := range keys {
				if i > 200 {
					break
				}
				msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
				if r < ' ' {
					msg = tea.KeyMsg{Type: tea.KeyType(r)}
				}
				e.Key(msg)
				e.View(7, 3, vim.Styles{})
			}
		}
	})
}

// Code has tabs, and a box that turned them into spaces would change it.
func TestEditor_KeepsTabs(t *testing.T) {
	t.Parallel()
	e := vim.New("if x {\n\treturn\n}")
	e.Edit()
	press(e, "ggjA nil<esc>")

	assert.Equal(t, "if x {\n\treturn nil\n}", e.Value())
	view := ansi.Strip(strings.Join(e.View(20, 3, vim.Styles{}), "\n"))
	assert.Contains(t, view, "    return nil")
	assert.NotContains(t, view, "\t")
}

func TestEditor_Indents(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, text, keys, want string }{
		{"o keeps the line's indent", "\ta", "ox", "\ta\n\tx"},
		{"O keeps the line's indent", "\ta", "Ox", "\tx\n\ta"},
		{"enter keeps the line's indent", "  a", "A<cr>x", "  a\n  x"},
		{"enter inside the indent adds none", "  a", "0i<cr>", "\n  a"},
		{"ctrl+t indents with a tab where the text has tabs", "\ta", "o<c-t>x", "\ta\n\t\tx"},
		{"ctrl+t indents with spaces where it has none", "a", "A<c-t>x", "    ax"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := vim.New(tt.text)
			e.Edit()
			press(e, "gg"+tt.keys)
			assert.Equal(t, tt.want, e.Value())
		})
	}
}

func TestEditor_AddLines(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, text, keys, want string }{
		{"in an empty box", "", "", "[\n\ta\n]"},
		{"under the cursor's line", "one\ntwo", "ggi", "one\n[\n\ta\n]\ntwo"},
		{"u takes them back at once", "one", "", "one\n[\n\ta\n]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := vim.New(tt.text)
			e.Edit()
			press(e, tt.keys)

			e.AddLines("[\n\ta\n]", 1)

			assert.Equal(t, tt.want, e.Value())
			assert.Equal(t, vim.Normal, e.Mode())
			press(e, "x")
			assert.Equal(t, strings.Replace(tt.want, "\ta", "\t", 1), e.Value(), "the cursor is on the line's first character")
			press(e, "uu")
			assert.Equal(t, tt.text, e.Value())
		})
	}
}
