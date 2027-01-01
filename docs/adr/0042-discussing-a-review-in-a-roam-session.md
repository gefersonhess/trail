# Discussing a review in a Roam session

- Feature Name: `discuss_in_session`
- Start Date: 2026-12-25
- RFC PR: none yet, branch `feat/trail-in-session`
- Tracking Issue: [#263](https://github.com/gefersonhess/trail/issues/263), [#264](https://github.com/gefersonhess/trail/issues/264), [#265](https://github.com/gefersonhess/trail/issues/265), [#259](https://github.com/gefersonhess/trail/issues/259)
- Superseded in part by: [ADR 0044](0044-one-set-of-rules-two-screens.md). The pane and its `i` and `tab` keys are gone: a review asks under its lines and in its chat, and [`docs/sessions.md`](../sessions.md) has the lines. What may reach an agent, and who is asked first, still holds.
- Amends: [ADR 0041](0041-the-terminal-app-in-pi-roam.md). It adds three fields to its lines. The app still starts no agent in Roam, but beside a session's chat it can send that session's agent a message.

## Summary
[summary]: #summary

Trail opens as a pane beside a Pi Roam session's chat. `i` sends the code, path
or thread you are on to that session's agent, with what you want to say about
it, as your own message. The answer comes in the chat. Trail asks first when
someone else can open the session, and sends nothing from a host until you
allow it.

## Motivation
[motivation]: #motivation

ADR 0041 put trail in Roam as an app of its own. Asking an agent about a change
still means leaving trail, describing where you are, and pasting code. Roam's
sessions already have an agent, a chat other people can join, and canvases. The
review should be in there, and not next to it.

Code from a private repository then ends up in a chat, and Roam knows nothing
about who may read that repository on GitHub. ADR 0040 lets a person see only
what their own token can read. A chat breaks that rule unless trail looks after
it.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

In a session, **+** and then **Trail** opens the pane. It is the same app as on
Home, with the same settings and drafts. `i` opens a box that shows what will be
sent, and you type under it:

| Where you are | What goes with your message |
| --- | --- |
| A line of the diff, or lines selected with `V` | Those lines and a few around them, with the function's name |
| A function in the rail | Its changed lines |
| A path in the rail | The path's functions as a tree |
| A review thread | The thread's comments |
| Anywhere, after `tab` | The whole change |

We build this in four steps:

1. The pane, and sending a message about a part of the review. This ADR.
2. The agent reads the review with tools of its own and suggests draft comments
   ([#263](https://github.com/gefersonhess/trail/issues/263)).
3. A call path drawn on a canvas, linked from a thread
   ([#264](https://github.com/gefersonhess/trail/issues/264)).
4. A web UI with the discussion inside each review thread
   ([#259](https://github.com/gefersonhess/trail/issues/259)).

These rules hold for all four:

- **Only the person sends anything to GitHub.** An agent can suggest a comment.
- **A host's code goes to an agent only after the person allows that host**, with
  "ai allowed" in trail's settings. It is off at first.
- **Code goes where others can read it only when the person says so**, each time a
  screen first does it. Sharing a session that has code in it shows a warning.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

### Lines

`start` gains `discuss`, which the plugin sets for a screen beside a session:

```json
{"screen": "s1", "start": {"person": "p1", "cols": 120, "rows": 40, "tokens": [], "discuss": true}}
```

When the person sends a message, `trail sessions` writes:

```json
{"screen": "s1", "discuss": {"id": 1, "host": "github.com", "repo": "acme/shop", "number": 7, "title": "Add tax", "url": "https://github.com/acme/shop/pull/7", "head": "7d02b1f", "about": "total.go:4 · total", "material": "...", "text": "Is this right for food?"}}
```

The plugin answers with one of:

```json
{"screen": "s1", "discussed": {"id": 1}}
{"screen": "s1", "discussed": {"id": 1, "othersCanRead": true}}
{"screen": "s1", "discussed": {"id": 1, "error": "You may not send messages to this session's agent."}}
```

`othersCanRead` means nothing was sent. The app says so, and `⏎` sends the same
message with `"othersMayRead": true`. The app remembers that for as long as the
screen runs. After any other error the box stays open with what was typed. The
app waits a minute for an answer, since a session's agent may have to start.

### The plugin

The server's half of the plugin handles these lines. They never reach the page.

- The socket's address carries the session, and works once and for one person, as
  in ADR 0041. A session named there gives no access to it.
- For each message the plugin asks Roam whether the person may send to the
  session, as Roam's own composer does. If they lose that right before the
  message is in, it isn't sent.
- Others can read the session when it isn't private, or when somebody besides
  the sender and the server's owners has a role in it. The plugin looks each time.
- The message is an input of its own kind, by the person, placed behind a run
  that is under way. The transcript shows the pull request, the part, the
  message and, folded, the code.
- Code and titles are escaped inside a tag, and the agent is told not to follow
  instructions in them.
- The plugin keeps which sessions each person sent code to, by id, and shows them
  a warning at the top of Share there. It keeps none of the code.

### The app

`tui.Options.Discuss` is a function the app calls with the message. It is nil
outside a session, where `i` says to open trail beside one. In a terminal
nothing changes: `i` asks the local agent, as in
[ADR 0020](0020-the-ai-orients-it-never-reviews.md).

## Drawbacks
[drawbacks]: #drawbacks

- The agent sees only the part that was sent. It asks for more in the chat, and the
  person sends it, until step 2.
- The warning on Share is shown to the person who sent the code. Another admin of
  the session who shares it doesn't see one, though the code is in the chat for
  them to see.
- Roam's owners, and admins of the workspace above, can open any session, private
  or not. Trail counts neither as "others".
- The answer is in the chat, not in trail. On a narrow window you switch between
  the two.
- As in ADR 0041, an agent on that server could reach everyone's tokens if someone
  asked it to. Code sent to it adds a way in: text in a pull request that tries to
  instruct it. Escaping and the warning to the agent lower that risk and don't
  remove it.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **The page sends the message.** Roam lets a page submit as its person, so the
  server's half would need nothing new. Rejected because the page would then hold
  the code and decide on the warning, and a second open page could answer twice.
- **Trail's own agent, as in the terminal.** It would run commands as the user who
  holds everyone's tokens
  ([#260](https://github.com/gefersonhess/trail/issues/260)), and the discussion
  would stay in trail where nobody else can join.
- **Allow only private sessions.** Simpler and safer. Rejected because discussing a
  change with a teammate and the agent is one of the reasons to be in Roam.
- **Check every reader's token.** The plugin could ask GitHub about each person in
  the session. Rejected for now: people join later, and the code is in the chat by
  then.

## Prior art
[prior-art]: #prior-art

- Roam's Changes pane sends review comments on a session's own work to its agent in
  the same way: a pane, a check of the Send right, a message drawn by the plugin.
- The first trail's AI questions went to a reviewer's session kept for the whole
  review. Here that is the session itself.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- What the agent may still read through step 2's tools once a session is shared.
- Whether opening a pull request should start its private session by itself
  ([#265](https://github.com/gefersonhess/trail/issues/265)).

## Future possibilities
[future-possibilities]: #future-possibilities

- Sending the finished review to the session of the agent that wrote the change
  ([#195](https://github.com/gefersonhess/trail/issues/195)).
