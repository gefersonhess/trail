package tui

import "slices"

// binding is one command: the keys that run it, how the key is shown, a
// word or two for a box's bottom edge and the status line, and a sentence
// for the keys overlay.
type binding struct {
	keys  []string
	label string
	short string
	long  string
	// chip is the key as the bottom edge shows it, when label is too long
	// for it.
	chip string
}

// keymap is a pane's or the app's commands. One table feeds the bottom
// edge, the status line and the keys overlay, so they can't disagree.
type keymap []binding

// commands are every key the keymap names, for keyseq.feed.
func (m keymap) commands() []string {
	var out []string
	for _, b := range m {
		for _, k := range b.keys {
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out
}

// edge is the keymap as a bottom edge or the status line shows it.
func (m keymap) edge() [][2]string {
	out := make([][2]string, 0, len(m))
	for _, b := range m {
		if b.short == "" {
			continue
		}
		label := b.label
		if b.chip != "" {
			label = b.chip
		}
		out = append(out, [2]string{label, b.short})
	}
	return out
}

// globalKeys work on every screen, whatever has the focus, unless a text
// box has the keys.
var globalKeys = keymap{
	{keys: []string{"alt+1", "alt+2", "alt+3"}, label: "alt+1 2 3", long: "inbox, review, settings"},
	{keys: []string{"gt", "gT"}, label: "gt  gT", long: "next and previous screen"},
	{keys: []string{"gm"}, label: "gm", long: "the errors and warnings so far, to read and copy"},
	{keys: []string{"tab", "shift+tab"}, label: "tab  shift+tab", chip: "tab", short: "box", long: "next and previous box"},
	{keys: []string{"ctrl+h", "ctrl+j", "ctrl+k", "ctrl+l"}, label: "ctrl+h j k l", long: "the box to the left, below, above, to the right"},
	{keys: backKeys, label: "esc  -  q", long: "back one level; at the top of a screen, q quits"},
	{keys: []string{"?"}, label: "?", short: "keys", long: "show or hide these keys"},
	{keys: []string{hideKey}, label: hideKey, long: "hide your editor's window, or bring it back"},
	{keys: []string{"ctrl+c"}, label: "ctrl+c", long: "quit from anywhere"},
	{label: "mouse", long: "click selects, double click opens, drag selects lines, the wheel scrolls"},
}

// everywhereKeys are globalKeys, and the ones for what is around the app.
func (a *App) everywhereKeys() keymap {
	keys := globalKeys
	if a.opts.Folder != "" {
		keys = join(keys, keymap{
			{keys: []string{"gw"}, label: "gw", long: "the changes in this session's folder: uncommitted, or the whole branch"},
		})
	}
	if a.opts.OpenChat != nil {
		keys = join(keys, keymap{
			{keys: []string{"gc"}, label: "gc", short: "chat", long: "the pull request's own chat, whose agent works in a checkout of it"},
			{keys: []string{"gf"}, label: "gf", long: "on a thread of your own pull request: have its chat's agent fix that"},
		})
	}
	if a.hasChat() {
		keys = join(keys, keymap{
			{keys: []string{"gp"}, label: "gp", long: "have the agent draw the path on a canvas"},
		})
	}
	return keys
}

// typingKeys are what the text boxes answer. The boxes read their keys
// themselves; this only lists them in the keys overlay.
var typingKeys = keymap{
	{label: "esc", long: "from typing to normal mode; there, close a box with nothing to lose"},
	{label: "q", long: "in normal mode, close the box; twice to drop text you haven't saved"},
	{label: "i a I A o O", long: "type: here, after, at the line's start or end, on a new line"},
	{label: "h j k l w b e 0 ^ $ gg G", long: "move, with a count: 3w"},
	{label: "d c y", long: "delete, change or copy with a move: dw, c$, yG; dd cc yy take the line"},
	{label: "x D C p P", long: "delete a character, to the line's end; change to it; paste"},
	{label: "v V", long: "select characters or lines; then y d c"},
	{label: "u ctrl+r", long: "undo, redo"},
	{label: "ctrl+t", long: "while typing, indent the line"},
	{label: "ctrl+e", long: "in a comment or a reply: ask the agent what you typed, which only you see"},
	{label: "ctrl+g", long: "in a comment on the diff: suggest other code for its lines"},
}

// backKeys go back one level on every screen.
var backKeys = []string{"esc", "-", "q"}
