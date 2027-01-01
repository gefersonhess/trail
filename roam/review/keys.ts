/** What a key does in a review, each with what the page of keys says of it. */
export const KEYS = {
	nextStop: { keys: ["]s"], group: "move", about: "next change, in the order of the numbers" },
	previousStop: { keys: ["[s"], group: "move", about: "previous change" },
	into: { keys: ["]]"], group: "move", about: "into the call on the line, or to the next one; 2]] its second call" },
	out: { keys: ["[["], group: "move", about: "out to the line that calls this; 2[[ the second caller" },
	back: { keys: ["ctrl+o", "[o"], group: "move", about: "back to the line you were on" },
	forward: { keys: ["ctrl+i", "]o"], group: "move", about: "forward again" },
	definition: { keys: ["gd"], group: "move", about: "to where the name at the cursor is declared" },
	nextUnseen: { keys: ["]u"], group: "move", about: "next change you have not seen" },
	nextHunk: { keys: ["]h"], group: "move", about: "next hunk" },
	previousHunk: { keys: ["[h"], group: "move", about: "previous hunk" },
	nextChange: { keys: ["]c"], group: "move", about: "next changed line" },
	previousChange: { keys: ["[c"], group: "move", about: "previous changed line" },
	nextSaid: { keys: ["]t"], group: "move", about: "next thread or comment of yours" },
	previousSaid: { keys: ["[t"], group: "move", about: "previous thread or comment" },
	overview: { keys: ["go"], group: "move", about: "the overview" },

	peekNextStop: { keys: ["}s"], group: "window", about: "next change" },
	peekPreviousStop: { keys: ["{s"], group: "window", about: "previous change" },
	peekNextUnseen: { keys: ["}u"], group: "window", about: "next change you have not seen" },
	peekInto: { keys: ["}}"], group: "window", about: "the call on the line; 2}} its second call" },
	peekOut: { keys: ["{{"], group: "window", about: "who calls this; 2{{ the second caller" },
	peekDefinition: { keys: ["gD"], group: "window", about: "where the name at the cursor is declared" },
	peekNextChange: { keys: ["}c"], group: "window", about: "next changed line" },
	peekPreviousChange: { keys: ["{c"], group: "window", about: "previous changed line" },
	peekNextHunk: { keys: ["}h"], group: "window", about: "next hunk" },
	peekPreviousHunk: { keys: ["{h"], group: "window", about: "previous hunk" },

	down: { keys: ["j", "down"], group: "cursor", about: "line down" },
	up: { keys: ["k", "up"], group: "cursor", about: "line up" },
	left: { keys: ["h", "left"], group: "cursor", about: "left; side by side, over to the old line" },
	right: { keys: ["l", "right"], group: "cursor", about: "right" },
	word: { keys: ["w"], group: "cursor", about: "next word" },
	wordBack: { keys: ["b"], group: "cursor", about: "word before" },
	wordEnd: { keys: ["e"], group: "cursor", about: "end of the word" },
	lineStart: { keys: ["0", "^", "home"], group: "cursor", about: "start of the line" },
	lineEnd: { keys: ["$", "end"], group: "cursor", about: "end of the line" },
	top: { keys: ["gg"], group: "cursor", about: "top of the file" },
	bottom: { keys: ["G"], group: "cursor", about: "end of the file, or the line 30G names" },
	halfDown: { keys: ["ctrl+d"], group: "cursor", about: "half a page down" },
	halfUp: { keys: ["ctrl+u"], group: "cursor", about: "half a page up" },
	pageDown: { keys: ["ctrl+f", "pagedown"], group: "cursor", about: "a page down" },
	pageUp: { keys: ["ctrl+b", "pageup"], group: "cursor", about: "a page up" },
	center: { keys: ["zz"], group: "cursor", about: "put the line in the middle" },

	split: { keys: ["t"], group: "view", about: "side by side, or one column" },
	fold: { keys: ["o"], group: "view", about: "fold away the code around the change, or show it" },
	open: {
		keys: ["enter"],
		group: "view",
		about: "open the fold or the thread on the line; in the window, open it here",
	},
	unfold: { keys: ["za"], group: "view", about: "open or close the fold on the line" },
	pathLeft: { keys: ["|h"], group: "view", about: "the path on the left" },
	pathTop: { keys: ["|k"], group: "view", about: "the path on top" },
	pathBottom: { keys: ["|j"], group: "view", about: "the path at the bottom" },
	pathSidebar: { keys: ["|s"], group: "view", about: "the path in Pi Roam's sidebar" },
	pathHide: { keys: ["\\"], group: "view", about: "hide the path, or bring it back" },
	tree: { keys: ["tab"], group: "view", about: "to the call tree and back" },
	keys: { keys: ["?"], group: "view", about: "these keys" },

	hover: { keys: ["K"], group: "line", about: "what the name at the cursor is" },
	select: { keys: ["V"], group: "line", about: "select lines" },
	copy: { keys: ["y"], group: "line", about: "copy the line, or the selected ones" },
	seenHunk: { keys: ["mh"], group: "line", about: "mark the change on the line seen, or not" },
	seenPath: { keys: ["mr"], group: "line", about: "mark the whole path seen" },
	comment: { keys: ["cc", "cb"], group: "write", about: "comment on the line or the selected ones, as blocking" },
	commentQuestion: { keys: ["cq"], group: "write", about: "comment, as a question" },
	commentNit: { keys: ["cn"], group: "write", about: "comment, as a nit" },
	edit: { keys: ["ce"], group: "write", about: "edit your comment on the line" },
	drop: { keys: ["cd"], group: "write", about: "drop your comment on the line" },
	reply: { keys: ["r"], group: "write", about: "reply to the thread on the line" },
	resolve: { keys: ["x"], group: "write", about: "resolve the thread, or open it again" },
	filter: { keys: ["f"], group: "write", about: "among the threads: all, open, outdated or resolved ones" },
	threads: { keys: ["T"], group: "write", about: "the threads, and back to the code" },
	ask: { keys: ["ca"], group: "write", about: "ask the agent about the line or the selected ones" },
	ai: { keys: ["A"], group: "write", about: "what the agent says, and its review" },
	chat: { keys: ["gc"], group: "write", about: "the chat with the agent, beside the review" },
	comments: { keys: ["S"], group: "write", about: "your comments, and sending the review" },

	escape: { keys: ["escape", "q"], group: "line", about: "drop the selection, or close what is open" },
} as const satisfies Readonly<
	Record<string, { readonly keys: readonly string[]; readonly group: string; readonly about: string }>
>;

export type Command = keyof typeof KEYS;

/** What a key that opens the window does, as the key without shift. */
export const PEEKS: { readonly [command in Command]?: Command } = {
	peekNextStop: "nextStop",
	peekPreviousStop: "previousStop",
	peekNextUnseen: "nextUnseen",
	peekInto: "into",
	peekOut: "out",
	peekNextChange: "nextChange",
	peekPreviousChange: "previousChange",
	peekNextHunk: "nextHunk",
	peekPreviousHunk: "previousHunk",
	peekDefinition: "definition",
};

const BY_KEYS = new Map(
	(Object.keys(KEYS) as Command[]).flatMap((command) => KEYS[command].keys.map((keys) => [keys as string, command])),
);

/** The keys with names of their own; every other entry of the table is typed a character at a time. */
const NAMED: Readonly<Record<string, string>> = {
	ArrowDown: "down",
	ArrowUp: "up",
	ArrowLeft: "left",
	ArrowRight: "right",
	Home: "home",
	End: "end",
	PageDown: "pagedown",
	PageUp: "pageup",
	Enter: "enter",
	Escape: "escape",
	Tab: "tab",
};
const NAMES = new Set(Object.values(NAMED));
const STARTS = new Set(
	[...BY_KEYS.keys()].flatMap((keys) =>
		NAMES.has(keys) || keys.startsWith("ctrl+") ? [] : Array.from(keys.slice(1), (_, i) => keys.slice(0, i + 1)),
	),
);

type Press = Pick<KeyboardEvent, "key" | "ctrlKey" | "altKey" | "metaKey"> & {
	readonly getModifierState: (key: "AltGraph") => boolean;
};

/** A key as the table names it: the character it typed, whatever a layout needs to type it. */
function nameOf(event: Press): string | undefined {
	const { key, ctrlKey, altKey, metaKey } = event;
	if (metaKey) return undefined;
	const named = NAMED[key];
	if (named === undefined && [...key].length !== 1) return undefined;
	// Windows says ctrl and alt for AltGr, which many layouts need for a bracket.
	if (named === undefined && (event.getModifierState("AltGraph") || (ctrlKey && altKey))) return key;
	if (altKey) return undefined;
	return ctrlKey ? `ctrl+${named ?? key.toLowerCase()}` : (named ?? key);
}

export type Pressed =
	| { readonly typed: string }
	| { readonly typed: ""; readonly command: Command; readonly count: number | undefined }
	/** Not a key of the review. */
	| undefined;

/** What a key does after `typed`, what was typed so far of a count and a command of several keys. */
export function press(typed: string, event: Press): Pressed {
	const name = nameOf(event);
	if (name === undefined) return undefined;
	const [, count = "", before = ""] = /^(\d*)(.*)$/.exec(typed) ?? [];
	if (before === "" && /^\d$/.test(name) && (name !== "0" || count !== "")) return { typed: count + name };
	const command = BY_KEYS.get(before + name);
	if (command !== undefined) return { typed: "", command, count: count === "" ? undefined : Number(count) };
	if (STARTS.has(before + name)) return { typed: count + before + name };
	// A wrong second key drops the first, and does what it does by itself.
	if (before === "") return undefined;
	return name === "escape" ? { typed: "" } : press(count, event);
}
