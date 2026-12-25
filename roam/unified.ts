import type { FileDiff } from "./own.ts";

const CONTEXT_LINES = 3;

export type Piece = { readonly start: number; readonly text: string; readonly changed: boolean };
export type Line = {
	readonly kind: "same" | "old" | "new";
	readonly old: number | null;
	readonly new: number | null;
	readonly pieces: readonly Piece[];
};
export type Section = { readonly folded: boolean; readonly lines: readonly Line[] };

type Row = FileDiff["rows"][number];
type Spans = FileDiff["oldChanges"][number]["spans"];

export function unifiedLines(diff: FileDiff): Line[] {
	const oldSpans = new Map(diff.oldChanges.map(({ line, spans }) => [line, spans]));
	const newSpans = new Map(diff.newChanges.map(({ line, spans }) => [line, spans]));
	const marked = ([o, n]: Row) => (o !== null && oldSpans.has(o)) || (n !== null && newSpans.has(n));
	const same = (row: Row) => row[0] !== null && row[1] !== null && !marked(row);
	const unchanged = ([o, n]: Row): Line => ({
		kind: "same",
		old: o,
		new: n,
		pieces: pieces(diff.newLines[n! - 1] ?? ""),
	});

	const lines: Line[] = [];
	for (let start = 0; start < diff.rows.length; ) {
		let end = start + 1;
		if (same(diff.rows[start]!)) {
			lines.push(unchanged(diff.rows[start]!));
			start = end;
			continue;
		}
		while (end < diff.rows.length && !same(diff.rows[end]!)) end++;
		const run = diff.rows.slice(start, end);
		start = end;
		if (!run.some(marked)) {
			for (const row of run) if (row[1] !== null) lines.push(unchanged(row));
			continue;
		}
		for (const [o] of run) {
			if (o !== null) {
				lines.push({ kind: "old", old: o, new: null, pieces: pieces(diff.oldLines[o - 1] ?? "", oldSpans.get(o)) });
			}
		}
		for (const [, n] of run) {
			if (n !== null) {
				lines.push({ kind: "new", old: null, new: n, pieces: pieces(diff.newLines[n - 1] ?? "", newSpans.get(n)) });
			}
		}
	}
	return lines;
}

export function sections(lines: readonly Line[]): Section[] {
	const shown = new Array<boolean>(lines.length).fill(false);
	lines.forEach((line, at) => {
		if (line.kind !== "same") shown.fill(true, Math.max(0, at - CONTEXT_LINES), at + CONTEXT_LINES + 1);
	});
	const found: Section[] = [];
	for (let start = 0; start < lines.length; ) {
		let end = start + 1;
		while (end < lines.length && shown[end] === shown[start]) end++;
		found.push({ folded: !shown[start], lines: lines.slice(start, end) });
		start = end;
	}
	return found;
}

function pieces(text: string, spans: Spans = []): Piece[] {
	const at = characterOffsets(text);
	const found: Piece[] = [];
	const add = (from: number, to: number, changed: boolean) => {
		if (from < to) found.push({ start: from, text: text.slice(from, to), changed });
	};
	let done = 0;
	for (const [start, end] of spans) {
		add(done, at(start), false);
		add(at(start), at(end), true);
		done = at(end);
	}
	add(done, text.length, false);
	return found;
}

/** The server's ranges count UTF-8 bytes; a JavaScript string is sliced in UTF-16 units. */
function characterOffsets(text: string): (byte: number) => number {
	const bytes = new TextEncoder().encode(text);
	if (bytes.length === text.length) return (byte) => byte;
	const decoder = new TextDecoder("utf-8", { ignoreBOM: true });
	return (byte) => decoder.decode(bytes.subarray(0, byte)).length;
}
