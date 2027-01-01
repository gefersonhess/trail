package tui

// The panes' keymaps. A pane's handler reads only the keys its keymap
// names, through commands, so a key the handler answers can't go missing
// from the keys overlay.

var moveKeys = keymap{
	{keys: []string{"j", "k", "down", "up"}, label: "j k", long: "move"},
	{keys: []string{"gg", "G"}, label: "gg G", long: "the first and the last"},
}

var inboxMap = join(keymap{
	{keys: []string{"1", "2", "3", "4", "5"}, label: "1-5", long: "pick a section, from any box; the focus stays"},
	{keys: []string{"[", "]"}, label: "[ ]", long: "previous and next section"},
	{keys: []string{"J", "K"}, label: "J K", long: "previous and next repository, owner or host"},
	{keys: []string{"enter", "l", "right"}, label: "⏎ l", long: "in the sidebars, focus the pull requests; in them, open the review"},
	{keys: []string{"h", "left"}, label: "h", long: "in the pull requests, focus the sections"},
	{keys: []string{"za"}, label: "za", long: "in the repositories, fold or unfold an owner"},
	{keys: []string{"a"}, label: "a", long: "in the repositories, show or hide the ones with no open pull requests"},
	{keys: []string{"s"}, label: "s", long: "measure it: paths, changed functions, changes no test reaches"},
	{keys: []string{"d"}, label: "d", long: "done: out of the inbox until it changes"},
	{keys: []string{"m"}, label: "m", long: "mute: no notifications"},
	{keys: []string{"o"}, label: "o", long: "open it on GitHub"},
	{keys: []string{"/"}, label: "/", long: "filter by title, repository or author"},
}, moveKeys)

// inboxKeys are the inbox's keys; a page's inbox can show every section at
// once.
func (a *App) inboxKeys() keymap {
	if !a.opts.Page {
		return inboxMap
	}
	return join(keymap{{keys: []string{"0"}, label: "0", long: "every section but done"}}, inboxMap)
}

var settingsMap = join(keymap{
	{keys: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}, label: "1-9", long: "open that category, from either box"},
	{keys: []string{"[", "]"}, label: "[ ]", long: "previous and next category"},
	{keys: []string{"enter", " ", "l", "right"}, label: "⏎ space l", long: "open the category; on a setting, change it: cycle or toggle"},
	{keys: []string{"h", "left"}, label: "h", long: "back to the categories"},
	{keys: []string{"a"}, label: "a", long: "add a repository to the host, or a host"},
	{keys: []string{"d"}, label: "d", long: "remove the repository or the host; on instructions, back to trail's own"},
	{keys: []string{"w"}, label: "w", long: "on a repository: all its pull requests, or only where you're involved"},
	{keys: []string{"D"}, label: "D", long: "on a repository: whether draft pull requests are listed"},
	{keys: []string{"C"}, label: "C", long: "on a repository: whether its GitHub Discussions are in the inbox"},
	{keys: []string{"N"}, label: "N", long: "on a repository: what notifies you"},
}, moveKeys)

// messagesMap is the messages box's keys (ADR 0029).
var messagesMap = keymap{
	{keys: []string{"j", "k", "down", "up"}, label: "j k", short: "pick", long: "move"},
	{keys: []string{"gg", "G"}, label: "gg G", long: "the newest and the oldest"},
	{keys: []string{"ctrl+d", "ctrl+u"}, label: "ctrl+d ctrl+u", long: "scroll a long message"},
	{keys: []string{"y"}, label: "y", short: "copy", long: "copy the message"},
	{keys: []string{"esc", "q", "-", "gm"}, label: "esc", short: "close", long: "close the box"},
}

// widthKeys hide the rail and size the sidebar, in every pane of the review.
var widthKeys = keymap{
	{keys: []string{"\\"}, label: "\\", long: "hide or show the rail"},
	{keys: []string{"|h", "|k", "|j"}, label: "|h |k |j", long: "put the rail on the left, on top or at the bottom; each layout keeps its own"},
	{keys: []string{"<", ">", "="}, label: "< > =", long: "narrow, widen or fit the sidebar"},
}

// discussionMap is a discussion's keys (ADR 0026): the rail picks a thread,
// and inside one the threads pane's conversation keys work.
var discussionMap = join(keymap{
	{keys: []string{"]n"}, label: "]n", long: "the next thread with comments you haven't read"},
	{keys: []string{"l", "right", "enter"}, label: "l ⏎", long: "into the thread, or on the overview the body; on send, post the drafts"},
	{keys: []string{"h", "left"}, label: "h", long: "from the thread back to the rail"},
	{keys: []string{"r", "c"}, label: "r c", long: "reply to the thread, or to the comment under the cursor; a new comment"},
	{keys: []string{"e"}, label: "e", long: "edit your draft there, or the agent's suggestion, which makes it yours"},
	{keys: []string{"x"}, label: "x", long: "make the thread's first comment the answer, or no longer"},
	{keys: []string{"V", "y"}, label: "V y", long: "in the body or a thread: select lines; copy them; c and r quote them"},
	{keys: []string{"Y", "gY"}, label: "Y gY", long: "copy the link of the discussion, or of the comment under the cursor; as Markdown"},
	{keys: []string{"S"}, label: "S", long: "post the drafts, in order"},
	{keys: []string{"ctrl+d", "ctrl+u"}, label: "ctrl+d ctrl+u", long: "scroll the body; in a thread, move ten lines"},
	{keys: []string{"o", "R"}, label: "o R", long: "open the discussion on GitHub; read it again"},
	{keys: []string{"\\"}, label: "\\", long: "hide or show the rail; its threads move under the body"},
	{keys: []string{"|"}, label: "|", long: "hide or show the thread beside the body; l brings it back"},
	{keys: []string{"<", ">", "="}, label: "< > =", long: "narrow, widen or reset the body beside the thread"},
	{keys: []string{"tab", "shift+tab"}, label: "tab", long: "the next box: rail, body, thread"},
}, moveKeys)

// paneMap opens the review group's panes and leaves them for the rail.
var paneMap = join(keymap{
	{keys: []string{"T", "C", "S", "A"}, label: "T C S A", long: "the threads, commits, send and ai panes"},
	{keys: []string{"h", "left"}, label: "h", long: "back to the rail"},
}, widthKeys)

var railMap = join(keymap{
	{keys: []string{"ctrl+d", "ctrl+u"}, label: "ctrl+d ctrl+u", long: "scroll the preview"},
	{keys: []string{"}", "{"}, label: "} {", long: "the overview's next and previous section"},
	{keys: []string{"enter", "l", "right"}, label: "⏎ l", long: "open the selection: the diff, a pane, or start from overview"},
	{keys: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}, label: "1-9", long: "open path 1-9"},
	{keys: []string{"h", "left"}, label: "h", long: "fold the row's tree, or go up to its parent row"},
	{keys: []string{"za"}, label: "za", long: "fold or unfold a path's call tree or a file group"},
	{keys: []string{"gs"}, label: "gs", long: "only what changed since your last review, or everything"},
	{keys: []string{"r", "R"}, label: "r R", long: "reply on a thread, or resume; R reviews all from the start"},
	{keys: []string{"x", "u"}, label: "x u", long: "resolve a thread; undo the last resolve or finding triage"},
	{keys: []string{"y", "n"}, label: "y e n", long: "make an AI finding your draft comment, edit it first, or dismiss it"},
	{keys: []string{"a", "A", "i"}, label: "a A i", long: "run an AI review, jump to open findings, ask the AI"},
	{keys: []string{"N", "e"}, label: "N e", long: "write why you're here"},
	{keys: []string{"o", "Y"}, label: "o Y", long: "open a failing check or the pull request on GitHub; copy its link"},
	{keys: []string{"mr"}, label: "mr", long: "mark the path reviewed"},
	{keys: []string{"ctrl+p"}, label: "ctrl+p", long: "find a changed function"},
	{keys: []string{"T", "C", "S"}, label: "T C S", long: "the threads, commits and send panes"},
}, widthKeys, moveKeys)

var diffMap = join(keymap{
	{keys: []string{"j", "k", "down", "up"}, label: "j k", long: "move, with a count: 5j"},
	{keys: []string{"gg", "G"}, label: "gg G", long: "the first and the last line"},
	{keys: []string{"ctrl+d", "ctrl+u"}, label: "ctrl+d ctrl+u", long: "half a page"},
	{keys: []string{"{", "}"}, label: "{ }", long: "previous and next change"},
	{keys: []string{"]s", "[s"}, label: "]s [s", long: "next and previous change, in the order of their numbers"},
	{keys: []string{"]u"}, label: "]u", long: "next change you have not seen"},
	{keys: []string{"]c", "[c"}, label: "]c [c", long: "next and previous changed line, on to the next function"},
	{keys: []string{"]h", "[h"}, label: "]h [h", long: "next and previous hunk"},
	{keys: []string{"]t", "[t"}, label: "]t [t", long: "next and previous thread, comment or note"},
	{keys: []string{"]]", "[["}, label: "]] [[", long: "into the function the line calls (2]] the second); out to who calls this one (2[[ the second)"},
	{keys: []string{"ctrl+o", "[o", "]o"}, label: "ctrl+o [o ]o", long: "back to the line you were on before a jump; ]o forward again"},
	{keys: []string{"h", "l", "w", "b", "0", "$", "left", "right"}, label: "h l w b 0 $", long: "along the line, and by its names"},
	{keys: []string{"K", "gd"}, label: "K gd", long: "what the name at the cursor is; to where it is declared"},
	{keys: []string{"e", "E"}, label: "e E", long: "open the file in $EDITOR at this line; E gives it the whole screen"},
	{keys: []string{"t", "o"}, label: "t o", long: "unified or side by side; fold away the code outside the step"},
	{keys: []string{"p"}, label: "p", long: "a Markdown file rendered or as source"},
	{keys: []string{"V", "/", "n", "N"}, label: "V / n N", long: "select lines; search, next and previous match"},
	{keys: []string{"y"}, label: "y", long: "copy the selected lines, or the line"},
	{keys: []string{"cc", "cb", "cq", "cn"}, label: "cc cb cq cn", long: "comment: your default kind, blocking, question, nit"},
	{keys: []string{"gn"}, label: "gn", long: "write a note only you see, or edit the line's; saving it empty deletes it"},
	{keys: []string{"ce", "cd"}, label: "ce cd", long: "edit or delete your comment"},
	{keys: []string{"za"}, label: "za", long: "fold comments, threads and notes to the gutter, or unfold them"},
	{keys: []string{"enter", "r", "x"}, label: "⏎ r x", long: "open the line's thread, reply, resolve"},
	{keys: []string{"mh", "mr"}, label: "mh mr", long: "mark the hunk seen, mark the path reviewed"},
	{keys: []string{"a", "A", "i"}, label: "a A i", long: "run an AI review, jump to open findings, ask the AI"},
	{keys: []string{"y", "d"}, label: "y d", long: "in this line: make a finding your comment; delete your comment"},
	{keys: []string{"ctrl+p"}, label: "ctrl+p", long: "find a changed function"},
	{keys: []string{"T", "C", "S"}, label: "T C S", long: "the threads, commits and send panes"},
}, widthKeys)

// lineMap is what this line answers, besides the diff's keys.
var lineMap = keymap{
	{keys: []string{"e"}, label: "e", long: "edit your comment"},
	{keys: []string{"d"}, label: "d", long: "delete your comment"},
	{keys: []string{"y", "n"}, label: "y n", long: "make the AI finding your comment, or dismiss it"},
	{keys: []string{"r", "x"}, label: "r x", long: "reply on the thread, resolve it"},
}

var threadsMap = join(keymap{
	{keys: []string{"ctrl+d", "ctrl+u"}, label: "ctrl+d ctrl+u", long: "scroll the conversation"},
	{keys: []string{"enter"}, label: "⏎", long: "open the thread at its line; an outdated one at its file"},
	{keys: []string{"r"}, label: "r", long: "reply: ctrl+s keeps it for the review, ctrl+y posts it now"},
	{keys: []string{"x", "u"}, label: "x u", long: "resolve or reopen the thread; undo that"},
	{keys: []string{"f"}, label: "f", long: "open, outdated, resolved or all threads"},
	{keys: []string{"i"}, label: "i", long: "ask the AI about the thread"},
	{keys: []string{"}", "{"}, label: "} {", long: "the next and previous group: open, outdated, resolved"},
	{keys: []string{"o"}, label: "o", long: "open the pull request on GitHub"},
	{keys: []string{"l", "right"}, label: "l", long: "move into the conversation: j k move a line, esc comes back"},
	{keys: []string{"V"}, label: "V", long: "in the conversation: select lines; y copies them, r quotes them"},
	{keys: []string{"y"}, label: "y", long: "in the conversation: copy the selected lines, or the comment"},
	{keys: []string{"Y", "gY"}, label: "Y gY", long: "copy the comment's link; as a Markdown link"},
}, moveKeys, paneMap)

var aiMap = join(keymap{
	{keys: []string{"y", "e", "n", "u"}, label: "y e n u", long: "make the finding your draft comment, edit it first, dismiss it; undo that"},
	{keys: []string{"enter", "l", "right"}, label: "⏎ l", long: "open the finding at its line"},
	{keys: []string{"}", "{"}, label: "} {", long: "the next and previous group: open, kept, dismissed"},
	{keys: []string{"ctrl+d", "ctrl+u"}, label: "ctrl+d ctrl+u", long: "scroll the finding's code"},
	{keys: []string{"a", "i"}, label: "a i", long: "run the ai review again; ask the ai"},
}, moveKeys, paneMap)

var commitsMap = join(keymap{
	{keys: []string{"enter"}, label: "⏎", long: "review this commit, or the marked run"},
	{keys: []string{"V"}, label: "V", long: "start or stop marking a run"},
	{keys: []string{"a"}, label: "a", long: "back to the whole change"},
	{keys: []string{"}", "{"}, label: "} {", long: "the commits since your review, or those before"},
}, moveKeys, paneMap)

var sendMap = join(keymap{
	{keys: []string{"v"}, label: "v", long: "cycle the verdict"},
	{keys: []string{"b"}, label: "b", long: "write the overall comment"},
	{keys: []string{" ", "s"}, label: "space", long: "include the comment or leave it out"},
	{keys: []string{"d"}, label: "d", long: "remove the comment, or the run V marks; y confirms"},
	{keys: []string{"V"}, label: "V", long: "start or stop marking a run"},
	{keys: []string{"D"}, label: "D", long: "remove every comment left out with space; y confirms"},
	{keys: []string{"u"}, label: "u", long: "bring back what the last removal took"},
	{keys: []string{"n"}, label: "n", long: "keep the comments a removal asks about"},
	{keys: []string{"enter"}, label: "⏎", long: "go to the comment's line"},
	{keys: []string{"}", "{"}, label: "} {", long: "the next and previous kind: blocking, questions, nits, replies"},
	{keys: []string{"y"}, label: "y", long: "copy the review as markdown"},
	{keys: []string{"S"}, label: "S", long: "send it: to GitHub as one review, or your folder's to the session's agent"},
	{keys: []string{"T", "C"}, label: "T C", long: "the threads and commits panes"},
	{keys: []string{"h", "left"}, label: "h", long: "back to the rail"},
}, moveKeys, widthKeys)

// join is the keymaps one after another, in a new slice.
func join(maps ...keymap) keymap {
	var out keymap
	for _, m := range maps {
		out = append(out, m...)
	}
	return out
}
