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

**Find something** with `/` in the file, or `ctrl+p` for a changed function or a file by its name. The browser's own find
sees only the lines on screen.

**What a name is** shows with `K`, and `gd` goes to where it is declared. Both ask the repository's language server.

A Markdown file shows as it reads. `p` shows its source. Diagrams and the repository's pictures are drawn.

## Commits

`C` lists the commits. Pick one, or a few in a row, to review only those, and `a` for the whole change again. What you saw
and wrote stays. The review is sent from the whole change.

## Threads and comments

**Comment** with `cc` on a line, on the lines `V` selected, or on the lines you went over with the mouse. The box opens
under them. `ctrl+s` keeps the comment for the review, and `ctrl+y` starts a thread on GitHub at once. `tab` changes its
kind and `ctrl+g` adds a code suggestion. The box has Vim's modes, as Trail's other boxes do, and keeps what you typed
when you close it.

A thread or a comment shows in a few words at the end of its line. Enter opens it there, `r` replies and `x` resolves.

`T` lists the pull request's threads by who waits for whom. `S` lists your comments that are not sent, and the review goes
out from the end of that list: as a comment, an approval, a request for changes or a draft on GitHub. **Leave out** keeps
a comment for yourself. The comments on a session's changes go to its agent, or to the clipboard as Markdown.

**A note** with `gn` is on a line too, and only you see it. The overview lists your notes.

Under the review in Pi Roam's sidebar, **threads** and **comments** open the same lists and say how many wait.

## The agent

Nobody else sees what is in a blue frame, and nothing in one goes to GitHub.

**Ask about the code** with `ca` on a line or on selected lines, or with `ctrl+e` in the box you are writing in. The
answer shows under the line. **Make it a comment** puts it in a box for you to edit first. A thread and a comment of yours
have **Ask the agent about this** too, and on your own pull request a thread has **Fix this**.

**Go deeper** with `gc`, which opens the review's chat on the right. Your questions are already in it, and lines you
selected go into its message box. A pull request has a chat of its own, which works in its own copy of the code. A
session's changes use that session's chat. `gp` asks the agent to draw the path you are on, on a canvas there.

`A` opens the agent's part of the review. The agent reviews the change only when you ask it there, with your instructions
if you wrote any. What it suggests is listed until you keep, edit or discard it.

The code of a pull request goes to an agent only after you allow it for its host, and Trail asks first when others can
read the chat.

**The overview** (`go`) comes before any code: why you are here, with a line of your own on it, the checks that fail,
changed functions no test reaches, and what the change does to the public API and the dependencies. `gs` shows only the
commits since your last review, and the whole change again.

After more than a week away, the overview says which commits and comments are new. Commits that only merge the base don't
count. The agent can write you a note about the rest.

How Trail serves a review to this page is in [docs/sessions.md](../../docs/sessions.md), and why it is built this way in
[ADR 0044](../../docs/adr/0044-one-set-of-rules-two-screens.md).
