import { githubTags, type MarkdownBlock, MarkdownBlocks } from "@earendil-works/elanor-markdown/core";
import type { CodeLine, Side } from "../trail/review-messages.ts";

export const isMarkdown = (path: string): boolean => /\.(md|markdown|mdx)$/i.test(path);

/** A part of a Markdown file as it reads, which changes as a whole: a paragraph, a list, a table. */
export type Block = {
	readonly kind: CodeLine["k"];
	readonly side: Side;
	readonly block: MarkdownBlock;
	readonly from: number;
	readonly to: number;
	/** Its lines that changed, or its first one. */
	readonly line: number;
	readonly endLine: number;
};

type Part = Pick<Block, "block" | "from" | "to">;

function partsOf(lines: readonly string[]): readonly Part[] {
	const { settled, open } = new MarkdownBlocks({ allowedTags: githubTags }).update(lines.join("\n"));
	let at = 1;
	return [...settled, ...open].flatMap((block) => {
		const own = block.source.split("\n");
		const first = own.findIndex((line) => line.trim() !== "");
		const last = own.findLastIndex((line) => line.trim() !== "");
		const start = at;
		at += own.length - 1;
		return first < 0 ? [] : [{ block, from: start + first, to: start + last }];
	});
}

const partAt = (parts: readonly Part[], line: number | undefined) =>
	line === undefined ? undefined : parts.find(({ from, to }) => line >= from && line <= to);

/**
 * A Markdown file as it reads, with what changed: the old version of a block stands over its new one, and a
 * block that is gone stands where it was.
 */
export function blocksOf(lines: readonly CodeLine[]): readonly Block[] {
	const on = (of: "o" | "n") => lines.filter((line) => line[of] !== undefined);
	const [olds, news] = [partsOf(on("o").map(({ t }) => t)), partsOf(on("n").map(({ t }) => t))];
	/** The new version of an old block: the one that kept a line of it. */
	const became = new Map<Part, Part>();
	const changed = { o: new Map<Part, number[]>(), n: new Map<Part, number[]>() };
	for (const { k, o, n } of lines) {
		const [old, now] = [partAt(olds, o), partAt(news, n)];
		if (k === "del" && old !== undefined) changed.o.set(old, [...(changed.o.get(old) ?? []), o!]);
		else if (k === "add" && now !== undefined) changed.n.set(now, [...(changed.n.get(now) ?? []), n!]);
		else if (k === "same" && old !== undefined && now !== undefined && !became.has(old)) became.set(old, now);
	}
	const out: Block[] = [];
	const done = new Set<Part>();
	const add = (part: Part, side: Side, kind: Block["kind"], at: readonly number[] = [part.from]) => {
		if (done.has(part)) return;
		done.add(part);
		out.push({ ...part, side, kind, line: at[0]!, endLine: at.at(-1)! });
	};
	for (const { k, o, n } of lines) {
		if (k === "del") {
			const old = partAt(olds, o);
			if (old !== undefined && !became.has(old)) add(old, "base", "del", changed.o.get(old));
			continue;
		}
		const now = partAt(news, n);
		if (now === undefined || done.has(now)) continue;
		const before = olds.filter((old) => changed.o.has(old) && became.get(old) === now);
		for (const old of before) add(old, "base", "del", changed.o.get(old));
		const isChanged = changed.n.has(now) || before.length > 0;
		add(now, "head", isChanged ? "add" : "same", changed.n.get(now));
	}
	return out;
}

/** The block a line is in, or the one after it. */
export function blockAt(blocks: readonly Block[], { side, line }: { readonly side: Side; readonly line: number }) {
	const at = blocks.findIndex((one) => one.side === side && line <= one.to);
	return at < 0 ? blocks.length - 1 : at;
}

/** The lines some blocks stand for, on the side of the last of them. */
export function linesOfBlocks(blocks: readonly Block[]) {
	const last = blocks.at(-1);
	if (last === undefined) return undefined;
	const on = blocks.filter(({ side }) => side === last.side);
	const [line, endLine] = blocks.length === 1 ? [last.line, last.endLine] : [on[0]!.from, last.to];
	return { side: last.side, line, ...(endLine > line ? { endLine } : {}) };
}

/** Where a command that moves leads among the blocks, or undefined for one that means nothing there. */
export function amongBlocks(
	command: string,
	count: number | undefined,
	blocks: readonly Block[],
	at: number,
	[first, last]: readonly [first: number, last: number],
): number | undefined {
	const n = count ?? 1;
	const page = Math.max(1, last - first);
	const way = command.startsWith("next") ? 1 : -1;
	switch (command) {
		case "nextChange":
		case "previousChange":
		case "nextHunk":
		case "previousHunk": {
			for (let i = at + way; i >= 0 && i < blocks.length; i += way) if (blocks[i]!.kind !== "same") return i;
			return undefined;
		}
	}
	const to = {
		down: at + n,
		up: at - n,
		halfDown: at + Math.ceil(page / 2) * n,
		halfUp: at - Math.ceil(page / 2) * n,
		pageDown: at + page * n,
		pageUp: at - page * n,
		top: 0,
		bottom: count === undefined ? blocks.length - 1 : blockAt(blocks, { side: "head", line: count }),
	}[command];
	return to === undefined ? undefined : Math.min(Math.max(to, 0), blocks.length - 1);
}

/** What a picture of `file` shows, as GitHub reads its address: a file of the repository, or another server's. */
export function pictureOf(file: string, address: string): { readonly path: string } | { readonly host: string } {
	const other = /^(?:([a-z][a-z0-9+.-]*):)?(?:\/\/([^/?#]*))?/i.exec(address);
	if (other?.[1] !== undefined || other?.[2] !== undefined) return { host: other[2] || other[1] || "" };
	let path = address.replace(/[?#].*$/s, "");
	try {
		path = decodeURIComponent(path);
	} catch {}
	const parts = path.startsWith("/") ? [] : file.split("/").slice(0, -1);
	for (const part of path.split("/")) {
		if (part === "..") parts.pop();
		else if (part !== "" && part !== ".") parts.push(part);
	}
	return { path: parts.join("/") };
}
