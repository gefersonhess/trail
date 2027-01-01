# Trail review

A review as a page of its own in Pi Roam: its call tree, its code, and keys that move through both.

It installs together with [Trail](../trail/README.md), which runs `trail` and keeps the sign-in to GitHub. Without that
plugin a review can't open.

## Start a review

- Press ⌘K (Ctrl+K) and pick **Review a pull request**. It lists the ones that need you, and takes a pasted link or
  `owner/repo#12`.
- In a session, ⌘K and **Review this session's changes**, or **+** next to Chat and **Review changes**.

A pull request has one review, however you open it. Your reviews are under **Trail** in the sidebar with how much of each
you have seen, and an amber dot on one that needs you. Only you can open them. A review leaves the list once its pull
request is merged or closed and you open another, or when you remove it.

The chat you already have with the agent about a pull request moves beside its review, with its messages.

## Move through it

Press `?` in a review for its keys.

**The call path** goes where you want it. Press `|` and then `h` for the left, `k` for the top, `j` for the bottom or `s`
for Pi Roam's own sidebar, or pick one under **Path**. `\` hides it and brings it back. Side by side and one column each
remember their own place. While Pi Roam's sidebar is folded, a path that lives there shows on top.

**A window over the code** shows somewhere else without leaving where you are. Type a movement key with `}` or `{` in
place of `]` or `[`: `}s` for the next change, `}}` into the call, `{{` out to the caller. Holding Shift while you click a
call, a hint or a function in the path does the same. Inside it the plain keys move on and `ctrl+o` goes back a step.
Enter opens what it shows as the main view, and Esc closes it. What only the window showed doesn't count as seen.

## Threads and comments

**Comment** with `cc` on a line, on the lines `V` selected, or on the lines you went over with the mouse. The box opens
under them. `ctrl+s` keeps the comment for the review, and `ctrl+y` starts a thread on GitHub at once. `tab` changes its
kind and `ctrl+g` adds a code suggestion. The box has Vim's modes, as Trail's other boxes do, and keeps what you typed
when you close it.

A thread or a comment shows in a few words at the end of its line. Enter opens it there, `r` replies and `x` resolves.

`T` lists the pull request's threads by who waits for whom. `S` lists your comments that are not sent, and the review goes
out from the end of that list: as a comment, an approval, a request for changes or a draft on GitHub. **Leave out** keeps
a comment for yourself. A folder's comments can be copied as Markdown.

Under the review in Pi Roam's sidebar, **threads** and **comments** open the same lists and say how many wait.

The agent is not on this page yet. Use Trail for it: both show the same review, comments and threads.

How Trail serves a review to this page is in [docs/sessions.md](../../docs/sessions.md), and why it is built this way in
[ADR 0044](../../docs/adr/0044-one-set-of-rules-two-screens.md).
