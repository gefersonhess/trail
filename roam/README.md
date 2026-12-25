# Trail

Review a change by following its calls, with [trail](https://github.com/gefersonhess/trail), in Pi Roam.

This is the first step of [ADR 0040](https://github.com/gefersonhess/trail/blob/main/docs/adr/0040-trail-in-pi-roam.md):
only the owner of the Pi Roam server can use it, on repositories on that machine. It shows the changed files and their
diffs. Paths, comments and pull requests aren't here yet.

## Install

`trail-server` and `git` have to be on the `PATH` that Pi Roam starts with, and difftastic's `difft` for diffs that
ignore formatting.

```sh
npm install --ignore-scripts
pi-roam plugin install "$PWD"
```

Then open **Trail** from Home, and give the repository's folder and two revisions.

## Develop

```sh
npm run format
npm run check
npm test            # needs trail-server and git
npm run test:page
pi-roam apply       # load an edit into the running Pi
```
