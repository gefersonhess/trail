# The AI orients and suggests; it never reviews

- Feature Name: `ai_orients`
- Start Date: 2026-12-13
- RFC PR: [gefersonhess/trail#88](https://github.com/gefersonhess/trail/pull/88)
- Tracking Issue: [gefersonhess/trail#57](https://github.com/gefersonhess/trail/issues/57)

## Summary

trail can ask an AI agent (Claude Code or pi) about a review: an overview of
what the change does, findings worth a look, and answers to questions. What
the agent says is never the review. A finding becomes a comment only when the
reviewer turns it into one of theirs, nothing the agent does marks code as
read, and only the reviewer's own comments are sent. Each run is a fresh
agent session, on demand, and a pull request's code goes to the agent only
from hosts the reviewer allowed.

## Motivation

The reviewer wants an overview like GitHub Next's Projections when coming
back to a pull request, and a second pair of eyes on the risky parts. They
also want to keep reviewing the code themselves. An AI that marks hunks read,
or posts comments under their name, would make the review look done when it
isn't. Code from an on-prem GitHub may not be allowed to leave the company's
machines at all.

## Guide-level explanation

On the resume card, `a` asks the agent about the review. The ai pane then
shows:

- a few sentences on what the change does to the system;
- findings, each with a severity, a place and a sentence;
- which head it ran on, so a later push shows the answer is stale.

On a finding, `y` writes it into a draft comment of yours, which you edit
and send like any other, and `n` dismisses it. `?` opens the ask box, a
question about the change answered from the same material.

The pane says "you still read every line". The seen counts, the paths
reviewed and the verdict come only from what you do.

The agent runs only if `ai.agent` names one in `config.toml`. For a pull
request, its host also needs `ai = true`; a local review needs nothing more,
since the code is already on your machine and in your hands.

## Reference-level explanation

- **One fresh session per run.**
  - `claude -p --output-format json`, or `pi -p`, with the prompt on stdin.
  - The working directory is an empty temporary directory. The agent gets
    the material in the prompt rather than browsing a checkout, and it can't
    change files the review reads.
  - A question in the ask box is a new run, given the earlier questions and
    answers.
- **The prompt** holds:
  - the instructions: trail's own, or `ai.instructions` from `config.toml`
    when set, which replace only them;
  - the projections (`review/projections`);
  - the paths' names;
  - each changed file's diff, cut at a size limit;
  - the instructions to answer in JSON:
    `{"overview": "...", "findings": [{"severity": "blocking|question|nit", "path": "...", "line": 0, "function": "...", "text": "..."}]}`.
- **Findings are kept** in the review state with the head they ran on.
  Dismissed ones stay dismissed for that head. A finding turned into a
  comment is a normal draft comment from then on.
- **Nothing else changes.** Seen hunks, reviewed paths, verdicts and sends
  never read the agent's output.
- **The gate:** a pull request's review runs the agent only when
  `host.ai` is true; otherwise `a` says the host doesn't allow it.

## Drawbacks

- An answer costs time and money, so it runs only when asked; the card
  doesn't fill in by itself.
- A fresh session per run forgets earlier runs except what the prompt
  carries back.
- Cutting large diffs means the agent may miss what was cut. The prompt says
  so.

## Rationale and alternatives

- **Run on every open.** Rejected: slow, and it spends the reviewer's budget
  on pull requests they only glance at.
- **Let the agent browse the checkout.** Better answers on big changes, but
  the reviewer can't see what it read, and a coding agent with write access
  to the clone could change what the review shows.
- **Post findings as their own comments**, labelled as the AI's. Rejected:
  the author sees them under the reviewer's name, and the reviewer then owns
  words they didn't write.
- **AI allowed for every host by default.** Rejected for on-prem hosts, whose
  code may not be allowed to leave; one switch per host is easy to set once.

## Prior art

- GitHub Next's Projections: a narrated overview of a change's effect on the
  system, which the resume card's graph and the ai overview follow.
- GitHub Copilot code review posts its own review. trail deliberately
  doesn't.

## Unresolved questions

- Whether `pi` reports JSON the same way; trail reads its plain output and
  looks for the JSON object in it.

## Future possibilities

- Showing findings as marks in the graph, the tree and the diff's gutter.
- Keeping one agent session across a review with `--resume`.
