/** What a terminal sends for a key, or nothing for one the browser keeps. */

const ESC = "\x1b";

/** Keys sent as `ESC [ <letter>`, with their modifiers when any is held. */
const LETTERED: Readonly<Record<string, string>> = {
	ArrowUp: "A",
	ArrowDown: "B",
	ArrowRight: "C",
	ArrowLeft: "D",
	End: "F",
	Home: "H",
};

/** Keys sent as `ESC [ <number> ~`. */
const NUMBERED: Readonly<Record<string, number>> = {
	Insert: 2,
	Delete: 3,
	PageUp: 5,
	PageDown: 6,
	F5: 15,
	F6: 17,
	F7: 18,
	F8: 19,
	F9: 20,
	F10: 21,
	F11: 23,
	F12: 24,
};

const PLAIN: Readonly<Record<string, string>> = { Enter: "\r", Escape: ESC, Tab: "\t", Backspace: "\x7f" };

export type Key = {
	readonly key: string;
	readonly ctrlKey?: boolean;
	readonly altKey?: boolean;
	readonly shiftKey?: boolean;
	readonly metaKey?: boolean;
};

/** `apple`: Option types characters there, so it is Alt only for keys that type none. */
export function keyInput(event: Key, apple: boolean): string | undefined {
	const { key, ctrlKey: ctrl = false, altKey: alt = false, shiftKey: shift = false } = event;
	if (event.metaKey) return undefined;
	if (key === "Tab" && shift) return `${ESC}[Z`;
	const held = 1 + (shift ? 1 : 0) + (alt ? 2 : 0) + (ctrl ? 4 : 0);
	const lettered = LETTERED[key];
	if (lettered !== undefined) return held === 1 ? `${ESC}[${lettered}` : `${ESC}[1;${held}${lettered}`;
	const numbered = NUMBERED[key];
	if (numbered !== undefined) return `${ESC}[${numbered}${held === 1 ? "" : `;${held}`}~`;
	const plain = PLAIN[key];
	if (plain !== undefined) return alt ? ESC + plain : plain;
	if ([...key].length !== 1) return undefined;
	if (ctrl) {
		// AltGr is Ctrl and Alt together, and types a character.
		if (alt) return key;
		const code = key === " " ? 0 : key.toUpperCase().charCodeAt(0) - 64;
		return code >= 0 && code < 32 ? String.fromCharCode(code) : undefined;
	}
	return alt && !apple ? ESC + key : key;
}

export const pasteInput = (text: string): string => `${ESC}[200~${text.replaceAll(ESC, "")}${ESC}[201~`;

export type Pointer = "press" | "move" | "release" | "wheelUp" | "wheelDown";

/** A mouse event at a cell counted from 0, for the left button. */
export function mouseInput(kind: Pointer, column: number, row: number): string {
	const button = { press: 0, release: 0, move: 32, wheelUp: 64, wheelDown: 65 }[kind];
	return `${ESC}[<${button};${column + 1};${row + 1}${kind === "release" ? "m" : "M"}`;
}
