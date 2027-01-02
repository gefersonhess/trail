import type { CodeLine, Outline, ReviewNode, Side } from "../trail/review-messages.ts";

/** How many unchanged lines stay beside what isn't folded away. */
const CONTEXT = 3;

/** A row of code as it is drawn: a line, a pair of lines side by side, or lines folded away. Lines are by index. */
export type Row =
	| { readonly kind: "line"; readonly line: number; readonly dim: boolean }
	| { readonly kind: "pair"; readonly left?: number; readonly right?: number; readonly dim: boolean }
	| { readonly kind: "fold"; readonly from: number; readonly to: number; readonly dim: boolean };

export type Shape = {
	/** The function on screen: the rest of the file is dimmed. */
	readonly node?: ReviewNode | undefined;
	readonly split: boolean;
	/** Unchanged lines are folded away; around a function, everything outside it. */
	readonly folded: boolean;
	/** The folds opened by hand, each by its first line's index. */
	readonly open: ReadonlySet<number>;
};

export const isInside = ({ o, n }: CodeLine, node: ReviewNode | undefined): boolean => {
	if (node === undefined) return true;
	if (n !== undefined) return n >= node.lines[0] && n <= node.lines[1];
	return node.baseLines !== undefined && o !== undefined && o >= node.baseLines[0] && o <= node.baseLines[1];
};

export function rowsOf(lines: readonly CodeLine[], { node, split, folded, open }: Shape): readonly Row[] {
	const dim = lines.map((line) => !isInside(line, node));
	const kept = new Array<boolean>(lines.length).fill(!folded);
	if (folded) {
		lines.forEach(({ k }, i) => {
			if (node === undefined ? k === "same" : dim[i]) return;
			kept.fill(true, Math.max(0, i - CONTEXT), i + CONTEXT + 1);
		});
	}
	const out: Row[] = [];
	for (let i = 0; i < lines.length; ) {
		let end = i + 1;
		if (!kept[i]) {
			while (end < lines.length && !kept[end] && dim[end] === dim[i]) end++;
			if (end - i > 1 && !open.has(i)) {
				out.push({ kind: "fold", from: i, to: end, dim: dim[i]! });
				i = end;
				continue;
			}
		}
		if (!split) {
			for (let k = i; k < end; k++) out.push({ kind: "line", line: k, dim: dim[k]! });
			i = end;
			continue;
		}
		if (lines[i]!.k === "same") {
			for (let k = i; k < end; k++) {
				const { o } = lines[k]!;
				out.push({ kind: "pair", ...(o === undefined ? {} : { left: k }), right: k, dim: dim[k]! });
			}
			i = end;
			continue;
		}
		end = i;
		while (end < lines.length && lines[end]!.k !== "same") end++;
		const pairs = new Map<number, { left?: number; right?: number; dim: boolean }>();
		for (let k = i; k < end; k++) {
			const pair = pairs.get(lines[k]!.r) ?? { dim: true };
			pair[lines[k]!.k === "del" ? "left" : "right"] = k;
			pair.dim &&= dim[k]!;
			pairs.set(lines[k]!.r, pair);
		}
		for (const [, pair] of [...pairs].sort(([a], [b]) => a - b)) out.push({ kind: "pair", ...pair });
		i = end;
	}
	return out;
}

const isLine = ({ o, n }: CodeLine, side: Side, line: number) => (side === "head" ? n : o) === line;

/** The row that shows a line, or the fold it is in; -1 when the file doesn't have it. */
export function rowOfLine(rows: readonly Row[], lines: readonly CodeLine[], side: Side, line: number): number {
	const index = lines.findIndex((one) => isLine(one, side, line));
	if (index < 0) return -1;
	return rows.findIndex((row) =>
		row.kind === "line"
			? row.line === index
			: row.kind === "pair"
				? row.left === index || row.right === index
				: index >= row.from && index < row.to,
	);
}

/** The line a row stands for, on `side` when it has one there. */
export function lineOfRow(
	row: Row,
	lines: readonly CodeLine[],
	side: Side = "head",
): { readonly side: Side; readonly line: number; readonly index: number } {
	const of = (index: number, on: Side) => {
		const { o, n } = lines[index]!;
		return n !== undefined && (on === "head" || o === undefined)
			? { side: "head" as const, line: n, index }
			: { side: "base" as const, line: o!, index };
	};
	if (row.kind === "line") return of(row.line, lines[row.line]!.k === "del" ? "base" : "head");
	if (row.kind === "fold") return of(row.from, "head");
	const index = side === "base" ? (row.left ?? row.right) : (row.right ?? row.left);
	return of(index!, index === row.left && index !== row.right ? "base" : side);
}

/** Whether a row shows a change. */
export const isChange = (row: Row, lines: readonly CodeLine[]): boolean =>
	row.kind === "line"
		? lines[row.line]!.k !== "same"
		: row.kind === "pair" && [row.left, row.right].some((i) => i !== undefined && lines[i]!.k !== "same");

/** The first row of the next run of changes from row `at`, or -1. */
export function nextChange(rows: readonly Row[], lines: readonly CodeLine[], at: number, way: 1 | -1): number {
	const starts = (i: number) =>
		isChange(rows[i]!, lines) && !rows[i]!.dim && (i === 0 || !isChange(rows[i - 1]!, lines) || rows[i - 1]!.dim);
	for (let i = at + way; i >= 0 && i < rows.length; i += way) if (starts(i)) return i;
	return -1;
}

/** The hunk a line of `file` is in. */
export function hunkAt({ files, hunks }: Outline, file: string, line: CodeLine | undefined): string | undefined {
	if (line === undefined || line.k === "same") return undefined;
	return files
		.find(({ path }) => path === file)
		?.hunks.find((id) => {
			const hunk = hunks[id]!;
			const [span, at] = line.k === "del" ? [hunk.old, line.o!] : [hunk.new, line.n!];
			return at >= span.start && at < span.start + span.count;
		});
}

/** The first row of the next hunk from row `at`, or -1. */
export function nextHunk(
	rows: readonly Row[],
	lines: readonly CodeLine[],
	outline: Outline,
	file: string,
	at: number,
	way: 1 | -1,
): number {
	const hunkOf = (i: number) => {
		const row = rows[i];
		if (row === undefined || row.kind === "fold" || row.dim) return undefined;
		const shown = row.kind === "line" ? [row.line] : [row.left, row.right];
		return shown.map((k) => (k === undefined ? undefined : hunkAt(outline, file, lines[k]))).find((id) => id);
	};
	const now = hunkOf(at);
	for (let i = at + way; i >= 0 && i < rows.length; i += way) {
		const id = hunkOf(i);
		if (id === undefined || id === now) continue;
		while (way === -1 && hunkOf(i - 1) === id) i--;
		return i;
	}
	return -1;
}
