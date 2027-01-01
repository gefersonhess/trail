/** A range of a line that is drawn its own way. */
export type Mark = { readonly from: number; readonly to: number; readonly as: string };
/** Text drawn in one way, and where in its line it starts. */
export type Piece = { readonly from: number; readonly text: string; readonly as: string };

/** Cuts a line wherever one of its marks starts or ends. */
export function piecesOf(text: string, marks: readonly Mark[]): readonly Piece[] {
	const cuts = [...new Set([0, text.length, ...marks.flatMap(({ from, to }) => [from, to])])]
		.filter((at) => at >= 0 && at <= text.length)
		.sort((a, b) => a - b);
	return cuts.slice(0, -1).map((from, i) => ({
		from,
		text: text.slice(from, cuts[i + 1]),
		as: marks
			.filter((mark) => mark.from <= from && mark.to >= cuts[i + 1]!)
			.map(({ as }) => as)
			.join(" "),
	}));
}

const LETTER = /[\p{L}\p{N}_$]/u;
/** The name `at` is in, or the next one of its line. */
export function nameAt(text: string, at: number): { readonly from: number; readonly name: string } | undefined {
	for (const { 0: name, index } of text.matchAll(/[\p{L}_][\p{L}\p{N}_]*/gu))
		if (index + name.length > at) return { from: index, name };
	return undefined;
}

const kind = (text: string, at: number) => {
	const char = text[at];
	return char === undefined || /\s/.test(char) ? 0 : LETTER.test(char) ? 1 : 2;
};

/** Where `w`, `b` and `e` go in a line; -1 when it has no such word, for the line after or before. */
export const words = {
	next(text: string, at: number): number {
		const from = kind(text, at);
		let i = at;
		while (i < text.length && kind(text, i) === from && from !== 0) i++;
		while (i < text.length && kind(text, i) === 0) i++;
		return i < text.length ? i : -1;
	},
	back(text: string, at: number): number {
		let i = at - 1;
		while (i >= 0 && kind(text, i) === 0) i--;
		if (i < 0) return -1;
		while (i > 0 && kind(text, i - 1) === kind(text, i)) i--;
		return i;
	},
	end(text: string, at: number): number {
		let i = at + 1;
		while (i < text.length && kind(text, i) === 0) i++;
		if (i >= text.length) return -1;
		while (i + 1 < text.length && kind(text, i + 1) === kind(text, i)) i++;
		return i;
	},
};
