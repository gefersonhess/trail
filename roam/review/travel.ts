import type { CodeLine, Side } from "../trail/review-messages.ts";
import type { Command } from "./keys.ts";
import { type Files, nodeOf, type Spot } from "./model.ts";
import { again, beside, type Ground, goTo, into, type Nav, out, step, unseen } from "./moves.ts";
import { words } from "./pieces.ts";
import { lineOfRow, nextChange, nextHunk, type Row, rowOfLine, rowsOf } from "./rows.ts";

/** The code a move starts from, as it is on screen. */
export type View = {
	readonly lines: readonly CodeLine[];
	readonly rows: readonly Row[];
	readonly row: number;
	readonly split: boolean;
	/** The first and the last row on screen. */
	readonly screen: readonly [first: number, last: number];
};

const NONE: ReadonlySet<number> = new Set();

export const indexOf = (lines: readonly CodeLine[], { side, line }: Pick<Spot, "side" | "line">) =>
	lines.findIndex((one) => (side === "head" ? one.n : one.o) === line);

const pairOf = (row: Row | undefined, side: "left" | "right") => row?.kind === "pair" && row[side] !== undefined;

/** To a row of the file on screen. */
export function toRow(nav: Nav, { rows, lines, split }: View, to: number, on?: Side, column?: number): Nav {
	const { here } = nav;
	const row = rows[Math.min(Math.max(to, 0), rows.length - 1)];
	if (here === undefined || row === undefined) return nav;
	const { side, line } = lineOfRow(row, lines, split ? (on ?? here.side) : "head");
	return { ...nav, say: "", here: { ...here, side, line, at: column ?? here.at } };
}

/** Where a command that moves leads, or undefined for one that doesn't. */
export function travel(command: Command, count: number | undefined, nav: Nav, ground: Ground, view: View) {
	const { outline, files } = ground;
	const n = count ?? 1;
	switch (command) {
		case "nextStop":
		case "previousStop": {
			let to = nav;
			for (let i = 0; i < n; i++) to = step(to, ground, command === "nextStop" ? 1 : -1);
			return to;
		}
		case "nextUnseen":
			return unseen(nav, ground);
		case "into":
			return into(nav, ground, n);
		case "out":
			return out(nav, ground, n);
		case "back":
		case "forward":
			return again(nav, command);
		case "overview":
			return goTo(nav, undefined, files);
	}
	const { here } = nav;
	if (here === undefined) return undefined;
	const { lines, rows, row, split, screen } = view;
	const text = lines[indexOf(lines, here)]?.t ?? "";
	const along = (at: number): Nav => ({ ...nav, here: { ...here, at } });
	const on = (to: number, side?: Side, column?: number) => toRow(nav, view, to, side, column);
	/** From the cursor, or from what is on screen when the mouse scrolled away from it. */
	const by = (rows: number) => on(Math.min(Math.max(row, screen[0]), screen[1]) + rows);
	const page = Math.max(2, screen[1] - screen[0] + 1);
	switch (command) {
		case "nextChange":
		case "previousChange":
		case "nextHunk":
		case "previousHunk": {
			const way = command === "nextChange" || command === "nextHunk" ? 1 : -1;
			const byChange = command === "nextChange" || command === "previousChange";
			const found = byChange
				? nextChange(rows, lines, row, way)
				: nextHunk(rows, lines, outline, here.file, row, way);
			if (found >= 0) return on(found, here.side, 0);
			if (!byChange) return { ...nav, say: way === 1 ? "No hunk below." : "No hunk above." };
			const to = step(nav, ground, way);
			return beside(ground, here, way) === undefined ? to : onChange(to, outline, files, way);
		}
		case "down":
			return by(n);
		case "up":
			return by(-n);
		case "halfDown":
			return by(Math.floor(page / 2) * n);
		case "halfUp":
			return by(-Math.floor(page / 2) * n);
		case "pageDown":
			return by((page - 2) * n);
		case "pageUp":
			return by(-(page - 2) * n);
		case "top":
			return on(0);
		case "bottom":
			return on(count === undefined ? rows.length - 1 : rowOfLine(rows, lines, "head", count));
		case "left":
			if (split && here.at === 0 && here.side === "head" && pairOf(rows[row], "left")) return on(row, "base", 0);
			return along(Math.max(0, Math.min(here.at, text.length) - n));
		case "right":
			if (split && here.at >= text.length - 1 && here.side === "base") return on(row, "head", 0);
			return along(Math.min(Math.max(0, text.length - 1), here.at + n));
		case "word":
		case "wordEnd": {
			const to = words[command === "word" ? "next" : "end"](text, here.at);
			return to >= 0 ? along(to) : on(row + 1, here.side, 0);
		}
		case "wordBack": {
			const to = words.back(text, here.at);
			return to >= 0 ? along(to) : on(row - 1, here.side, Number.MAX_SAFE_INTEGER);
		}
		case "lineStart":
			return along(0);
		case "lineEnd":
			return along(Math.max(0, text.length - 1));
	}
	return undefined;
}

/** The same move, landing on the first change of where it leads, or on the last one. */
function onChange(nav: Nav, outline: Ground["outline"], files: Files, way: 1 | -1): Nav {
	const { here } = nav;
	const lines = here === undefined ? undefined : files[here.file]?.lines;
	if (here === undefined || lines === undefined) return nav;
	const rows = rowsOf(lines, { node: nodeOf(outline, here.node), split: false, folded: false, open: NONE });
	const row = nextChange(rows, lines, way === 1 ? -1 : rows.length, way);
	if (row < 0) return nav;
	const { side, line } = lineOfRow(rows[row]!, lines);
	const { on: _, ...spot } = here;
	return { ...nav, here: { ...spot, side, line, at: 0 } };
}
