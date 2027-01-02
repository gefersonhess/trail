import type {
	Answers,
	CodeLine,
	Group,
	Marks,
	NameSpot,
	Outline,
	ReviewNode,
	Side,
	Stop,
} from "../trail/review-messages.ts";

/** Where the reviewer is: a line of a function on a path, or of a file. */
export type Spot = {
	/** The path it is on; -1 for a file on none. */
	readonly path: number;
	readonly node?: string;
	readonly file: string;
	/** The functions from where the path starts down to this one: the way they came. */
	readonly route: readonly string[];
	readonly side: Side;
	readonly line: number;
	readonly at: number;
	/** Its file shows the unchanged lines too: it is somewhere between the changes. */
	readonly whole?: true;
	/** What the cursor lands on once the file's names are here: the function's own name, or its call of another. */
	readonly on?: "name" | { readonly call: string };
};

/** A file as the page has it. */
export type FileView = {
	readonly lines?: readonly CodeLine[];
	readonly engine?: string;
	readonly names?: Answers["names"]["names"];
	readonly calls?: Answers["names"]["calls"];
	readonly error?: string;
};
export type Files = Readonly<Record<string, FileView>>;

export const GROUPS: readonly Group[] = ["tests", "unpathed", "unbuilt"];

export const nodeOf = (outline: Outline, id: string | undefined): ReviewNode | undefined =>
	id === undefined ? undefined : outline.nodes[id];

export const nameOf = (outline: Outline, id: string): string => nodeOf(outline, id)?.short ?? id;

export const fileName = (path: string): string => path.slice(path.lastIndexOf("/") + 1);

/** What a stop is called. */
export const stopName = (outline: Outline, { node, file }: Pick<Stop, "node" | "file">): string =>
	node === undefined ? fileName(file) : nameOf(outline, node);

/** The functions from a path's start down to its row at `index`, as the tree draws them. */
export function wayTo({ paths }: Outline, path: number, index: number): readonly string[] {
	const rows = paths[path]?.rows ?? [];
	const row = rows[index];
	if (row === undefined) return [];
	const way = row.kind === "chain" ? [...(row.chain ?? [])] : [row.node];
	let { depth } = row;
	for (let i = index - 1; i >= 0 && depth > 0; i--) {
		const above = rows[i]!;
		if (above.depth >= depth) continue;
		depth = above.depth;
		if (above.kind === "node") way.unshift(above.node);
		// The functions of a folded group call what is under it through their own chains: any of them is a way in.
		else if (above.kind === "group" && row.kind !== "chain") way.unshift(...(rows[i + 1]?.chain ?? []));
	}
	return way;
}

/** The row a path's tree first shows `node` on, in full where it does. */
const rowOf = ({ paths }: Outline, path: number, node: string): number => {
	const rows = paths[path]?.rows ?? [];
	const full = rows.findIndex((row) => row.kind === "node" && row.node === node && row.join !== true);
	return full >= 0 ? full : rows.findIndex((row) => row.kind !== "group" && (row.chain ?? [row.node]).includes(node));
};

const firstSpot = (node: ReviewNode): Pick<Spot, "side" | "line" | "at" | "on"> =>
	node.status === "deleted" && node.baseLines !== undefined
		? { side: "base", line: node.baseLines[0], at: 0, on: "name" }
		: { side: "head", line: node.lines[0], at: 0, on: "name" };

/** A function's name, on `path` by the way its tree shows, or by `route`. */
export function atNode(outline: Outline, id: string, path: number, route?: readonly string[]): Spot | undefined {
	const node = nodeOf(outline, id);
	if (node === undefined) return undefined;
	const way = route ?? wayTo(outline, path, rowOf(outline, path, id));
	return { path, node: id, file: node.file, route: way.includes(id) ? way : [...way, id], ...firstSpot(node) };
}

/** A row of a path's tree. */
export function atRow(outline: Outline, path: number, index: number): Spot | undefined {
	const row = outline.paths[path]?.rows[index];
	return row === undefined ? undefined : atNode(outline, row.node, path, wayTo(outline, path, index));
}

/** A file's first change, or its start. */
export function atFile(outline: Outline, file: string): Spot {
	const first = outline.files.find(({ path }) => path === file)?.hunks[0];
	const hunk = first === undefined ? undefined : outline.hunks[first];
	const base = hunk?.new.count === 0;
	const line = Math.max(1, (base ? hunk?.old.start : hunk?.new.start) ?? 1);
	return { path: -1, file, route: [], side: base ? "base" : "head", line, at: 0 };
}

export const atStop = (outline: Outline, stop: Stop): Spot | undefined =>
	stop.node === undefined ? atFile(outline, stop.file) : atNode(outline, stop.node, stop.path);

/** `spot` with its cursor on the word it lands on, once its file's names are known. */
export function landed(spot: Spot, files: Files): Spot {
	const { on, ...rest } = spot;
	const file = files[spot.file];
	if (on === undefined || file?.names === undefined) return spot;
	const found =
		on === "name"
			? file.names[spot.node ?? ""]
			: file.calls?.find(
					({ from, to, line, at }) => from === spot.node && to === on.call && line === spot.line && at >= 0,
				);
	if (found === undefined) return rest;
	return { ...rest, side: (found as NameSpot).side ?? spot.side, line: found.line, at: found.at };
}

/** The number of the stop `spot` is at, from 0, or -1 between stops. */
export const stopAt = ({ stops }: Outline, { node, file }: Pick<Spot, "node" | "file">): number =>
	stops.findIndex((stop) => (node === undefined ? stop.node === undefined && stop.file === file : stop.node === node));

const all = (hunks: readonly string[], seen: ReadonlySet<string>) => hunks.every((id) => seen.has(id));

export const seenOf = (marks: Marks | undefined): ReadonlySet<string> => new Set(marks?.seen);

export const hunksOf = ({ nodes, files }: Outline, { node, file }: Pick<Stop, "node" | "file">): readonly string[] =>
	(node === undefined ? files.find(({ path }) => path === file)?.hunks : nodes[node]?.hunks) ?? [];

export const stopSeen = (outline: Outline, stop: Pick<Stop, "node" | "file">, seen: ReadonlySet<string>): boolean =>
	all(hunksOf(outline, stop), seen);

/** The lines a stop adds and takes away. */
export function sizeOf(outline: Outline, stop: Pick<Stop, "node" | "file">): { added: number; removed: number } {
	const node = nodeOf(outline, stop.node);
	const within = (span: { start: number; count: number }, lines: readonly [number, number] | undefined) =>
		lines === undefined
			? span.count
			: Math.max(0, Math.min(span.start + span.count - 1, lines[1]) - Math.max(span.start, lines[0]) + 1);
	let [added, removed] = [0, 0];
	for (const id of hunksOf(outline, stop)) {
		const hunk = outline.hunks[id];
		if (hunk === undefined) continue;
		added += within(hunk.new, node?.status === "deleted" ? undefined : node?.lines);
		removed += within(hunk.old, node?.baseLines);
	}
	return { added, removed };
}
