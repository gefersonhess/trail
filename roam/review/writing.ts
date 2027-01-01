import type {
	Ai,
	Asked,
	CodeLine,
	Draft,
	Drafts,
	Finding,
	Kind,
	Outline,
	Side,
	Thread,
	Threads,
	Written,
} from "../trail/review-messages.ts";
import { atFile, atNode, fileName, nameOf, type Spot } from "./model.ts";
import type { Row } from "./rows.ts";

export const KINDS: readonly Kind[] = ["blocking", "question", "nit", "note"];

/** Lines a comment is on. */
export type Lines = Pick<Written, "path" | "side" | "line" | "endLine">;

export const lastOf = ({ line, endLine }: Pick<Lines, "line" | "endLine">): number => Math.max(line, endLine ?? line);

/** The smallest function of the review around a line. */
function nodeAt({ nodes }: Outline, path: string, side: Side, line: number): string | undefined {
	let found: { id: string; size: number } | undefined;
	for (const [id, { file, status, lines, baseLines }] of Object.entries(nodes)) {
		const span = side === "base" ? baseLines : status === "deleted" ? undefined : lines;
		if (file !== path || span === undefined || line < span[0] || line > span[1]) continue;
		const size = span[1] - span[0];
		if (found === undefined || size < found.size) found = { id, size };
	}
	return found?.id;
}

/** What a place in the code is called: its function, or its file. */
export function placeName(
	outline: Outline,
	{ path, side = "head", line, endLine }: Partial<Lines> & { path: string },
): string {
	const id = line === undefined ? undefined : nodeAt(outline, path, side, line);
	const name = id === undefined ? fileName(path) : nameOf(outline, id);
	if (line === undefined) return name;
	return endLine !== undefined && endLine > line ? `${name} · ${line} to ${endLine}` : `${name} · ${line}`;
}

/** A line of the review, in its function where it has one, or undefined for a file that is no part of it. */
export function atLine(outline: Outline, { path, side = "head", line }: Partial<Lines> & { path: string }) {
	if (!outline.files.some((file) => file.path === path)) return undefined;
	const id = line === undefined ? undefined : nodeAt(outline, path, side, line);
	const on = outline.paths.findIndex(({ rows }) =>
		rows.some((row) => row.node === id || row.chain?.includes(id ?? "") === true),
	);
	const { on: _, ...spot } = (id === undefined ? undefined : atNode(outline, id, on)) ?? atFile(outline, path);
	return (line === undefined ? spot : { ...spot, side, line, at: 0 }) satisfies Spot;
}

/** The lines some rows show, on one side: the new version where they have any of it. */
export function linesOf(rows: readonly Row[], lines: readonly CodeLine[], side: Side): Omit<Lines, "path"> | undefined {
	const on = (of: Side) => {
		const numbers = rows.flatMap((row) => {
			if (row.kind === "fold") return [];
			const index = row.kind === "line" ? row.line : of === "head" ? row.right : row.left;
			const number = index === undefined ? undefined : of === "head" ? lines[index]!.n : lines[index]!.o;
			return number === undefined ? [] : [number];
		});
		if (numbers.length === 0) return undefined;
		const [line, endLine] = [numbers[0]!, numbers.at(-1)!];
		return { side: of, line, ...(endLine > line ? { endLine } : {}) };
	};
	return on(side) ?? on(side === "head" ? "base" : "head");
}

/** Whether the last word in a thread is somebody else's. */
export const waitsOnYou = ({ comments }: Thread, viewer: string): boolean => comments.at(-1)?.author !== viewer;

export type Listed<T> = { readonly group: string; readonly items: readonly T[] };

const filled = <T>(groups: readonly Listed<T>[]) => groups.filter(({ items }) => items.length > 0);

export const FILTERS = ["all", "open", "outdated", "resolved"] as const;
export type Filter = (typeof FILTERS)[number];

export function threadGroups(of: Threads | undefined, filter: Filter = "all") {
	const shown =
		of?.threads.filter(
			({ resolved = false, outdated = false }) =>
				filter === "all" || (filter === "resolved" ? resolved : !resolved && (filter === "open" || outdated)),
		) ?? [];
	const open = shown.filter(({ resolved }) => resolved !== true);
	const isYours = (thread: Thread) => waitsOnYou(thread, of?.viewer ?? "");
	return filled([
		{ group: "waitingOnYou", items: open.filter(isYours) },
		{ group: "waitingOnThem", items: open.filter((thread) => !isYours(thread)) },
		{ group: "resolved", items: shown.filter(({ resolved }) => resolved === true) },
	]);
}

export const toSend = (of: Drafts | undefined): readonly Draft[] =>
	of?.drafts.filter(({ leftOut }) => leftOut !== true) ?? [];

export const draftGroups = (of: Drafts | undefined) =>
	filled([
		{ group: "toSend", items: toSend(of) },
		{ group: "onlyForYou", items: of?.drafts.filter(({ leftOut }) => leftOut === true) ?? [] },
	]);

/** What waits for the person in a review, as its rows in the sidebar say it. */
export const countsOf = (threads: Threads | undefined, drafts: Drafts | undefined, ai: Ai | undefined) => ({
	suggested: ai?.findings.filter(({ state }) => state === undefined).length ?? 0,
	waiting: threadGroups(threads).find(({ group }) => group === "waitingOnYou")?.items.length ?? 0,
	drafts: toSend(drafts).length,
	sent: drafts?.reviewed === true,
});

/** What the person asked the agent about a line. */
export const askedAt = (ai: Ai | undefined, path: string, side: Side, line: number): readonly Asked[] =>
	ai?.asked.filter(
		(one) =>
			one.thread === undefined &&
			one.path === path &&
			(one.side ?? "head") === side &&
			one.line !== undefined &&
			lastOf({ line: one.line, endLine: one.endLine }) === line,
	) ?? [];

export type Said = {
	readonly threads: readonly Thread[];
	readonly drafts: readonly Draft[];
	readonly asked: readonly Asked[];
	readonly findings: readonly Finding[];
};

/** What is said on a line: the threads on GitHub and the person's own comments, each at its last line, and what is
 * between them and the agent. */
export function saidAt(
	threads: Threads | undefined,
	drafts: Drafts | undefined,
	ai: Ai | undefined,
	path: string,
	side: Side,
	line: number | undefined,
): Said {
	if (line === undefined) return { threads: [], drafts: [], asked: [], findings: [] };
	return {
		asked: askedAt(ai, path, side, line),
		findings:
			ai?.findings.filter(
				(one) =>
					side === "head" &&
					one.state === undefined &&
					one.thread === undefined &&
					one.path === path &&
					one.line !== undefined &&
					lastOf({ line: one.line, endLine: one.endLine }) === line,
			) ?? [],
		threads: side === "base" ? [] : (threads?.threads.filter((one) => one.path === path && one.line === line) ?? []),
		drafts:
			drafts?.drafts.filter(
				(one) => one.thread === undefined && one.path === path && one.side === side && lastOf(one) === line,
			) ?? [],
	};
}

/** The open thread or comment of the person's after a line, or before it, and around again from the other end. */
export function nextSaid(
	{ files }: Outline,
	threads: Threads | undefined,
	drafts: Drafts | undefined,
	from: Pick<Lines, "path" | "line"> | undefined,
	way: 1 | -1,
): (Partial<Lines> & { path: string }) | undefined {
	const order = (path: string) => files.findIndex((file) => file.path === path);
	const all = [
		...(threads?.threads.filter(({ line, resolved }) => line !== undefined && resolved !== true) ?? []),
		...(drafts?.drafts.filter(({ thread }) => thread === undefined) ?? []).map(({ path, side, ...of }) => ({
			path,
			side,
			line: lastOf(of),
		})),
	]
		.map((one) => ({ one, at: [order(one.path), one.line ?? 0] as const }))
		.filter(({ at }) => at[0] >= 0)
		.sort((a, b) => way * (a.at[0] - b.at[0] || a.at[1] - b.at[1]));
	const here = from === undefined ? [-1, 0] : [order(from.path), from.line];
	return (all.find(({ at }) => way * (at[0] - here[0]! || at[1] - here[1]!) > 0) ?? all[0])?.one;
}

/** Whether a text has a code suggestion GitHub can apply. */
export const hasSuggestion = (body: string): boolean => /^ {0,3}(?:`{3,}|~{3,})suggestion\b/m.test(body);

/** The lines as a code suggestion to change, in a fence longer than any in them. */
export function suggestion(code: readonly string[]): string {
	const text = code.join("\n");
	let fence = "```";
	while (text.includes(fence)) fence += "`";
	return `${fence}suggestion\n${text}\n${fence}`;
}

/** The lines of a side from `line` to its last, and as many as `around` before and after. */
export const excerpt = (lines: readonly CodeLine[], { side, ...of }: Omit<Lines, "path">, around: number) => {
	const numberOf = (one: CodeLine) => (side === "head" ? one.n : one.o);
	const first = lines.findIndex((one) => numberOf(one) === of.line);
	const last = lines.findIndex((one) => numberOf(one) === lastOf(of));
	if (first < 0 || last < 0) return [];
	return lines.slice(Math.max(0, first - around), last + around + 1).map((line, i) => ({
		line,
		on: i + Math.max(0, first - around) >= first && i + Math.max(0, first - around) <= last,
	}));
};
