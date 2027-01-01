import type { Outline, ReviewPath, TreeRow } from "../trail/review-messages.ts";
import { GROUPS, nodeOf, type Spot, wayTo } from "./model.ts";

/** How many functions of a path show before the rest is asked for. */
const SHOWN = 30;

/** One line of the call tree. */
export type TreeItem =
	| { readonly kind: "path"; readonly path: number }
	| { readonly kind: "types"; readonly path: number }
	| {
			readonly kind: "row";
			readonly path: number;
			readonly index: number;
			readonly row: TreeRow;
			readonly lines: string;
	  }
	| { readonly kind: "more"; readonly path: number; readonly count: number }
	| { readonly kind: "files" }
	| { readonly kind: "file"; readonly file: string; readonly unbuilt: boolean };

/** The lines that hang a row from the one that calls it. */
function linesTo(rows: readonly TreeRow[], index: number): string {
	const { depth, join } = rows[index]!;
	if (depth === 0) return "";
	const goesOn = (at: number) => {
		for (let i = index + 1; i < rows.length; i++)
			if (rows[i]!.depth <= at) return rows[i]!.depth === at && rows[i]!.type !== true;
		return false;
	};
	const before = Array.from({ length: depth - 1 }, (_, i) => (goesOn(i + 1) ? "│" : " ")).join("");
	return before + (join === true ? "┆" : goesOn(depth) ? "├" : "└");
}

export type TreeOptions = {
	/** The paths folded to their name. */
	readonly folded: ReadonlySet<number>;
	/** The paths that show every function. */
	readonly whole: ReadonlySet<number>;
};

/** The call tree from top to bottom: every path, then the files on none. */
export function treeOf({ paths, groups }: Outline, { folded, whole }: TreeOptions): readonly TreeItem[] {
	const out: TreeItem[] = [];
	const named = paths.filter(({ rows }) => rows.some(({ type }) => type !== true)).length > 1;
	paths.forEach(({ rows }: ReviewPath, path) => {
		const onlyTypes = rows.every(({ type }) => type === true);
		if (named && !onlyTypes) out.push({ kind: "path", path });
		if (folded.has(path)) return;
		const calls = rows.filter(({ type }) => type !== true).length;
		const last = whole.has(path) ? calls : Math.min(calls, SHOWN);
		rows.forEach((row, index) => {
			if (index === last && index < calls) out.push({ kind: "more", path, count: calls - last });
			if (index >= last && index < calls) return;
			const before = out.at(-1);
			if (row.type === true && !(before?.kind === "row" && before.row.type === true))
				out.push({ kind: "types", path });
			out.push({ kind: "row", path, index, row, lines: linesTo(rows, index) });
		});
	});
	const files = GROUPS.flatMap((group) =>
		(groups[group] ?? []).map((file) => ({ file, unbuilt: group === "unbuilt" })),
	);
	if (files.length > 0) out.push({ kind: "files" });
	for (const file of files) out.push({ kind: "file", ...file });
	return out;
}

/** What a path is called: its first change, and how many others it has. */
export const pathName = ({ nodes }: Outline, { rows, name }: ReviewPath): string => {
	const first = rows.find(({ node }) => nodes[node]?.status !== "context");
	return first === undefined ? name : (nodeOf({ nodes } as Outline, first.node)?.short ?? name);
};

/** The item of what the code shows, or -1: of a function that is there twice, the one under the caller they came by. */
export function itemAt(outline: Outline, items: readonly TreeItem[], here: Spot | undefined): number {
	if (here === undefined) return -1;
	if (here.node === undefined) return items.findIndex((item) => item.kind === "file" && item.file === here.file);
	const there = items.flatMap((item, i) =>
		item.kind === "row" &&
		item.path === here.path &&
		item.row.kind !== "group" &&
		(item.row.chain ?? [item.row.node]).includes(here.node!)
			? [{ item, i }]
			: [],
	);
	const came = there.find(({ item }) => wayTo(outline, item.path, item.index).at(-2) === here.route.at(-2));
	return (came ?? there[0])?.i ?? -1;
}
