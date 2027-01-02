import type { TreeItem } from "./tree-rows.ts";

/** A piece of a line of the sideways tree: a rule, or the item at that index. */
export type BandPiece = { readonly column: number } & ({ readonly rule: string } | { readonly item: number });

/** Between a function and the first one it calls. */
const GAP = 5;

/** The call tree laid on its side, a line for every way to a leaf. `widthOf` is how many characters an item takes. */
export function bandOf(
	items: readonly TreeItem[],
	widthOf: (index: number) => number,
): readonly (readonly BandPiece[])[] {
	const lines: BandPiece[][] = [];
	const put = (line: number, piece: BandPiece) => {
		lines[line] = [...(lines[line] ?? []), piece];
	};
	const calls = items.flatMap((item, index) => {
		if (item.kind === "more") return [{ index, path: item.path, depth: 1 }];
		return item.kind === "row" && item.row.type !== true ? [{ index, path: item.path, depth: item.row.depth }] : [];
	});
	/** Lays a function and what it calls from `line` on, and says which line is free after it. */
	const lay = (at: number, line: number, column: number): number => {
		const { index, path, depth } = calls[at]!;
		put(line, { column, item: index });
		const children: number[] = [];
		let above = Number.POSITIVE_INFINITY;
		for (let i = at + 1; i < calls.length && calls[i]!.path === path && calls[i]!.depth > depth; i++) {
			if (calls[i]!.depth > above) continue;
			above = calls[i]!.depth;
			children.push(i);
		}
		if (children.length === 0) return line + 1;
		const rule = column + widthOf(index);
		put(line, { column: rule, rule: children.length > 1 ? " ─┬─ " : " ─── " });
		let free = line;
		children.forEach((child, i) => {
			if (i > 0) put(free, { column: rule + 2, rule: i === children.length - 1 ? "└─ " : "├─ " });
			const next = lay(child, free, rule + GAP);
			if (i < children.length - 1)
				for (let between = free + 1; between < next; between++) put(between, { column: rule + 2, rule: "│" });
			free = next;
		});
		return free;
	};
	let free = 0;
	calls.forEach(({ path, depth }, at) => {
		const before = calls[at - 1];
		if (before?.path !== path || depth === 0) free = lay(at, free, 0);
	});
	return lines.map((line) => [...line].sort((a, b) => a.column - b.column));
}
