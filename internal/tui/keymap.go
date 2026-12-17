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
	{keys: []string{"tab", "shift+tab"}, label: "tab  shift+tab", chip: "tab", short: "box", long: "next and previous box"},
	{keys: []string{"ctrl+h", "ctrl+j", "ctrl+k", "ctrl+l"}, label: "ctrl+h j k l", long: "the box to the left, below, above, to the right"},
	{keys: backKeys, label: "esc  -  q", long: "back one level; at the top of a screen, q quits"},
	{keys: []string{"?"}, label: "?", short: "keys", long: "show or hide these keys"},
	{keys: []string{"ctrl+c"}, label: "ctrl+c", long: "quit from anywhere"},
}

// backKeys go back one level on every screen.
var backKeys = []string{"esc", "-", "q"}
