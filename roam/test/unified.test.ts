import assert from "node:assert/strict";
import { describe, it } from "node:test";
import type { FileDiff } from "../own.ts";
import { type Line, sections, unifiedLines } from "../unified.ts";

const shown = (lines: readonly Line[]) =>
	lines.map(
		(line) =>
			`${{ same: " ", old: "-", new: "+" }[line.kind]}${line.pieces.map((p) => (p.changed ? `[${p.text}]` : p.text)).join("")}`,
	);

const diff = (over: Partial<FileDiff>): FileDiff => ({
	oldLines: [],
	newLines: [],
	rows: [],
	oldChanges: [],
	newChanges: [],
	...over,
});

describe("unifiedLines", () => {
	it("shows a changed run's old lines, then its new lines, with the changed tokens marked", () => {
		const lines = unifiedLines(
			diff({
				oldLines: ["a(1)", "b(1)", "end"],
				newLines: ["a(2)", "b(2)", "end"],
				rows: [
					[1, 1],
					[2, 2],
					[3, 3],
				],
				oldChanges: [
					{ line: 1, spans: [[2, 3]] },
					{ line: 2, spans: [[2, 3]] },
				],
				newChanges: [
					{ line: 1, spans: [[2, 3]] },
					{ line: 2, spans: [[2, 3]] },
				],
			}),
		);
		assert.deepEqual(shown(lines), ["-a([1])", "-b([1])", "+a([2])", "+b([2])", " end"]);
		assert.deepEqual(
			lines.map((line) => [line.old, line.new]),
			[
				[1, null],
				[2, null],
				[null, 1],
				[null, 2],
				[3, 3],
			],
		);
	});

	it("shows a run that only changes formatting as its new lines, unchanged", () => {
		const lines = unifiedLines(
			diff({
				oldLines: ["f(a, b)"],
				newLines: ["f(", "  a, b)"],
				rows: [
					[1, 1],
					[null, 2],
				],
			}),
		);
		assert.deepEqual(shown(lines), [" f(", "   a, b)"]);
	});

	it("reads the server's byte ranges on a line with accents and emoji", () => {
		const text = 'say("olá 🙂", x)';
		const start = Buffer.byteLength('say("olá 🙂", ');
		const lines = unifiedLines(
			diff({ newLines: [text], rows: [[null, 1]], newChanges: [{ line: 1, spans: [[start, start + 1]] }] }),
		);
		assert.deepEqual(shown(lines), ['+say("olá 🙂", [x])']);
	});
});

describe("sections", () => {
	const lines = (kinds: string): Line[] =>
		[...kinds].map((kind, at) => ({
			kind: kind === "+" ? "new" : "same",
			old: kind === "+" ? null : at + 1,
			new: at + 1,
			pieces: [],
		}));

	it("folds unchanged lines more than three away from a change", () => {
		assert.deepEqual(
			sections(lines(".....+.........+")).map(({ folded, lines }) => [folded, lines.length]),
			[
				[true, 2],
				[false, 7],
				[true, 3],
				[false, 4],
			],
		);
	});
});
