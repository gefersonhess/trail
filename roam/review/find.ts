import type { CodeLine, Outline } from "../trail/review-messages.ts";
import type { Mark } from "./pieces.ts";

/** Whether capitals matter: only when the person typed one. */
const fold = (text: string, query: string) => (query === query.toLowerCase() ? text.toLowerCase() : text);

/** Where `query` is in a line. */
export function foundIn(text: string, query: string): readonly Mark[] {
	if (query === "") return [];
	const out: Mark[] = [];
	const within = fold(text, query);
	for (let at = within.indexOf(query); at >= 0; at = within.indexOf(query, at + query.length))
		out.push({ from: at, to: at + query.length, as: "found" });
	return out;
}

/** The next place from `from` that has `query`, around again from the other end, or undefined for none. */
export function nextFound(
	lines: readonly CodeLine[],
	from: { readonly index: number; readonly at: number },
	query: string,
	way: 1 | -1,
): { readonly index: number; readonly at: number } | undefined {
	const all = lines.flatMap(({ t }, index) => foundIn(t, query).map((mark) => ({ index, at: mark.from })));
	const after = (one: { index: number; at: number }) => way * (one.index - from.index || one.at - from.at) > 0;
	return way === 1 ? (all.find(after) ?? all[0]) : (all.findLast(after) ?? all.at(-1));
}

export type Findable = { readonly key: string; readonly name: string; readonly file: string; readonly node?: string };

/** What can be gone to by name: the changed functions, then the files. */
export const findables = ({ nodes, files }: Outline): readonly Findable[] => [
	...Object.entries(nodes)
		.filter(([, { status }]) => status !== "context")
		.map(([id, { short, file }]) => ({ key: id, name: short, file, node: id })),
	...files.map(({ path }) => ({ key: `file ${path}`, name: path.slice(path.lastIndexOf("/") + 1), file: path })),
];

/** Those with every letter of `query` in order, in their name before those with it only in their path. */
export function matching(all: readonly Findable[], query: string): readonly Findable[] {
	const letters = [...query.toLowerCase().replaceAll(" ", "")];
	const has = (text: string) => {
		let at = -1;
		return letters.every((one) => {
			at = text.toLowerCase().indexOf(one, at + 1);
			return at >= 0;
		});
	};
	const byName = all.filter(({ name }) => has(name));
	return [...byName, ...all.filter((one) => !byName.includes(one) && has(`${one.file} ${one.name}`))];
}
