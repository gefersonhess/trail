import { type KeyTable, pressing } from "../review/press.ts";

/** What a key does in the list of pull requests. */
export const KEYS = {
	down: { keys: ["j", "down"], group: "move", about: "next pull request" },
	up: { keys: ["k", "up"], group: "move", about: "pull request before" },
	top: { keys: ["gg"], group: "move", about: "the first one" },
	bottom: { keys: ["G"], group: "move", about: "the last one" },
	halfDown: { keys: ["ctrl+d"], group: "move", about: "ten down" },
	halfUp: { keys: ["ctrl+u"], group: "move", about: "ten up" },

	open: { keys: ["enter", "l"], group: "pull", about: "start the review, or go on with it" },
	done: { keys: ["d"], group: "pull", about: "done: out of the list until it changes" },
	mute: { keys: ["m"], group: "pull", about: "mute: no alerts about it" },
	size: { keys: ["s"], group: "pull", about: "measure it: paths, changed functions, and what no test reaches" },
	github: { keys: ["o"], group: "pull", about: "open it on GitHub" },

	all: { keys: ["0"], group: "view", about: "every section but done" },
	waiting: { keys: ["1"], group: "view", about: "waiting on you" },
	requested: { keys: ["2"], group: "view", about: "asked of you" },
	yours: { keys: ["3"], group: "view", about: "yours" },
	watching: { keys: ["4"], group: "view", about: "watching" },
	finished: { keys: ["5"], group: "view", about: "done" },
	nextSection: { keys: ["]"], group: "view", about: "next section" },
	previousSection: { keys: ["["], group: "view", about: "section before" },
	nextRepo: { keys: ["J"], group: "view", about: "next repository or host" },
	previousRepo: { keys: ["K"], group: "view", about: "repository or host before" },
	everyRepo: { keys: ["a"], group: "view", about: "also the repositories with nothing open" },
	fold: { keys: ["za"], group: "view", about: "fold the host away, or open it" },
	filter: { keys: ["/"], group: "view", about: "filter by title, author, repository or number" },
	repositories: { keys: ["R"], group: "view", about: "the repositories you follow" },
	keys: { keys: ["?"], group: "view", about: "these keys" },
	escape: { keys: ["escape", "q"], group: "view", about: "drop the filter, then the repository" },
} as const satisfies KeyTable;

export type Command = keyof typeof KEYS;
export const press = pressing(KEYS);
