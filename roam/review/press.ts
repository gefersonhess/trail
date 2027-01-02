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

export type PressedKeys<Command> =
	| { readonly typed: string }
	| { readonly typed: ""; readonly command: Command; readonly count: number | undefined }
	/** Not a key of the page. */
	| undefined;

/** What a page does for each of its keys, as a table of them. */
export type KeyTable = Readonly<
	Record<string, { readonly keys: readonly string[]; readonly group: string; readonly about: string }>
>;

/** Reads the keys of `table`, one at a time after what was typed so far. */
export function pressing<Table extends KeyTable>(table: Table) {
	type Command = keyof Table & string;
	const byKeys = new Map(
		(Object.keys(table) as Command[]).flatMap((command) =>
			table[command]!.keys.map((keys) => [keys, command] as const),
		),
	);
	const starts = new Set(
		[...byKeys.keys()].flatMap((keys) =>
			NAMES.has(keys) || keys.startsWith("ctrl+") ? [] : Array.from(keys.slice(1), (_, i) => keys.slice(0, i + 1)),
		),
	);
	return function press(typed: string, event: Press): PressedKeys<Command> {
		const name = nameOf(event);
		if (name === undefined) return undefined;
		const [, count = "", before = ""] = /^(\d*)(.*)$/.exec(typed) ?? [];
		const command = byKeys.get(before + name);
		const isDigit = before === "" && /^\d$/.test(name);
		if (isDigit && (command === undefined || count !== "")) return { typed: count + name };
		if (command !== undefined) return { typed: "", command, count: count === "" ? undefined : Number(count) };
		if (starts.has(before + name)) return { typed: count + before + name };
		// A wrong second key drops the first, and does what it does by itself.
		if (before === "") return undefined;
		return name === "escape" ? { typed: "" } : press(count, event);
	};
}
