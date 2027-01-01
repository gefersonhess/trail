import assert from "node:assert/strict";
import { describe, it } from "node:test";
import type { CodeLine } from "../../trail/review-messages.ts";
import { hunkAt, lineOfRow, nextChange, type Row, rowOfLine, rowsOf } from "../rows.ts";
import { shop, shopFiles } from "./shop.ts";

const lines = shopFiles["payments.go"]!.lines!;
const charge = shop.outline.nodes["go:main.charge"]!;
const NONE = new Set<number>();
const shown = (rows: readonly Row[], of: readonly CodeLine[] = lines) =>
	rows.map((row) => {
		if (row.kind === "fold") return `… ${row.to - row.from}`;
		const text = (i: number | undefined) => (i === undefined ? "╱" : `${of[i]!.k[0]}${of[i]!.n ?? of[i]!.o}`);
		return row.kind === "line" ? text(row.line) : `${text(row.left)}|${text(row.right)}`;
	});

describe("the rows of a function", () => {
	it("are its whole file, dimmed outside it", () => {
		const rows = rowsOf(lines, { node: charge, split: false, folded: false, open: NONE });
		assert.equal(rows.length, lines.length);
		const bright = rows.flatMap((row) => (row.kind === "line" && !row.dim ? [lines[row.line]!] : []));
		assert.deepEqual([bright[0]!.n, bright.at(-1)!.n, bright.filter(({ k }) => k === "del").length], [25, 34, 1]);
	});

	it("fold away outside it, a few lines kept, until the fold is opened", () => {
		const folded = rowsOf(lines, { node: charge, split: false, folded: true, open: NONE });
		const [first] = folded;
		assert.ok(first?.kind === "fold");
		assert.equal(folded.filter(({ dim, kind }) => dim && kind === "line").length, 6);
		const opened = rowsOf(lines, { node: charge, split: false, folded: true, open: new Set([first.from]) });
		assert.ok(opened[0]?.kind === "line");
		assert.equal(rowOfLine(folded, lines, "head", 2), 0);
		assert.equal(rowOfLine(opened, lines, "head", 2), 1);
	});
});

describe("side by side", () => {
	const small: CodeLine[] = [
		{ k: "same", o: 1, n: 1, t: "a", r: 0 },
		{ k: "del", o: 2, t: "b", r: 1 },
		{ k: "add", n: 2, t: "B", r: 1 },
		{ k: "add", n: 3, t: "c", r: 2 },
		{ k: "same", o: 3, n: 4, t: "d", r: 3 },
	];
	const rows = rowsOf(small, { split: true, folded: false, open: NONE });

	it("puts the lines that belong together beside each other", () => {
		assert.deepEqual(shown(rows, small), ["s1|s1", "d2|a2", "╱|a3", "s4|s4"]);
	});

	it("stands for the line of the side asked for, when there is one", () => {
		assert.deepEqual(lineOfRow(rows[1]!, small), { side: "head", line: 2, index: 2 });
		assert.deepEqual(lineOfRow(rows[1]!, small, "base"), { side: "base", line: 2, index: 1 });
		assert.deepEqual(lineOfRow(rows[2]!, small, "base"), { side: "head", line: 3, index: 3 });
		assert.equal(rowOfLine(rows, small, "base", 3), 3);
	});
});

describe("the next change", () => {
	it("is the start of the next run of changed lines, in the function", () => {
		const rows = rowsOf(lines, { node: charge, split: false, folded: false, open: NONE });
		const start = rowOfLine(rows, lines, "head", 25);
		const first = nextChange(rows, lines, start, 1);
		assert.equal(first, start + 1);
		assert.equal(nextChange(rows, lines, first, 1), -1);
		assert.equal(nextChange(rows, lines, first + 3, -1), first);
	});
});

describe("the hunk of a line", () => {
	it("is found on either side, and on no unchanged line", () => {
		const added = lines.find(({ n }) => n === 31);
		assert.ok(charge.hunks.includes(hunkAt(shop.outline, "payments.go", added)!));
		const removed = lines.find(({ k, o }) => k === "del" && o === 16);
		assert.ok(charge.hunks.includes(hunkAt(shop.outline, "payments.go", removed)!));
		assert.equal(
			hunkAt(
				shop.outline,
				"payments.go",
				lines.find(({ n }) => n === 25),
			),
			undefined,
		);
	});
});
