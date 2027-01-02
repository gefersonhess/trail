import { type KeyTable, pressing } from "../review/press.ts";

/** What a key does in a discussion. */
export const KEYS = {
	down: { keys: ["j", "down"], group: "move", about: "next thread, or comment inside one" },
	up: { keys: ["k", "up"], group: "move", about: "thread or comment before" },
	top: { keys: ["gg"], group: "move", about: "the first one" },
	bottom: { keys: ["G"], group: "move", about: "the last one" },
	nextNew: { keys: ["]n"], group: "move", about: "next thread with comments you haven't read" },
	enter: { keys: ["l", "enter", "right"], group: "move", about: "into the thread, comment by comment" },
	halfDown: { keys: ["ctrl+d"], group: "move", about: "scroll down" },
	halfUp: { keys: ["ctrl+u"], group: "move", about: "scroll up" },

	reply: { keys: ["r"], group: "write", about: "reply, quoting what you selected" },
	comment: { keys: ["c"], group: "write", about: "a comment that starts a thread, quoting what you selected" },
	edit: { keys: ["e"], group: "write", about: "edit your draft, or the agent's suggestion" },
	drop: { keys: ["d"], group: "write", about: "drop the draft" },
	send: { keys: ["S"], group: "write", about: "send your drafts, in the order you wrote them" },
	answer: { keys: ["x"], group: "write", about: "make the thread the answer, or no longer" },
	suggest: { keys: ["a"], group: "write", about: "ask the agent for an answer, which comes as a draft" },

	chat: { keys: ["A"], group: "view", about: "the chat about it beside it, or away" },
	copy: { keys: ["y"], group: "view", about: "copy the comment's text" },
	link: { keys: ["Y"], group: "view", about: "copy its link" },
	github: { keys: ["o"], group: "view", about: "open it on GitHub" },
	refresh: { keys: ["R"], group: "view", about: "read it again" },
	keys: { keys: ["?"], group: "view", about: "these keys" },
	out: { keys: ["h", "left"], group: "move", about: "out of the thread" },
	back: { keys: ["escape", "q"], group: "view", about: "out of the thread, then back to the list" },
} as const satisfies KeyTable;

export type Command = keyof typeof KEYS;
export const press = pressing(KEYS);
