import assert from "node:assert/strict";
import { it } from "node:test";
import type { CodeLine } from "../../trail/review-messages.ts";
import { amongBlocks, blockAt, blocksOf, linesOfBlocks, pictureOf } from "../blocks.ts";
import { foundIn, matching, nextFound } from "../find.ts";

/** A diff, written as `git diff` writes one. */
function diff(text: string): readonly CodeLine[] {
	let [o, n] = [0, 0];
	return text.split("\n").map((line, r) => {
		const t = line.slice(1);
		if (line[0] === "-") return { k: "del", o: ++o, t, r };
		if (line[0] === "+") return { k: "add", n: ++n, t, r };
		return { k: "same", o: ++o, n: ++n, t, r };
	});
}

const readme = diff(
	[
		" # Shop",
		" ",
		" Sells things.",
		"-Old words.",
		"+New words.",
		" ",
		"-Gone for good.",
		"- ",
		" - one",
		"+- two",
		" - three",
	].join("\n"),
);

it("reads a Markdown file as blocks, the old version over the new one", () => {
	assert.deepEqual(
		blocksOf(readme).map(({ kind, side, line, endLine, block }) => [kind, side, line, endLine, block.source.trim()]),
		[
			["same", "head", 1, 1, "# Shop"],
			["del", "base", 4, 4, "Sells things.\nOld words."],
			["add", "head", 4, 4, "Sells things.\nNew words."],
			["del", "base", 6, 6, "Gone for good."],
			["add", "head", 7, 7, "- one\n- two\n- three"],
		],
	);
});

it("moves among the blocks, and knows their lines", () => {
	const blocks = blocksOf(readme);
	assert.equal(blockAt(blocks, { side: "head", line: 7 }), 4);
	assert.equal(amongBlocks("nextChange", undefined, blocks, 0, [0, 4]), 1);
	assert.equal(amongBlocks("nextChange", undefined, blocks, 4, [0, 4]), undefined);
	assert.equal(amongBlocks("down", 9, blocks, 0, [0, 4]), 4);
	assert.equal(amongBlocks("word", undefined, blocks, 0, [0, 4]), undefined);
	assert.deepEqual(linesOfBlocks(blocks.slice(1)), { side: "head", line: 3, endLine: 8 });
});

it("finds the file a picture is in", () => {
	assert.deepEqual(pictureOf("docs/a.md", "img/x%20y.png?raw=1"), { path: "docs/img/x y.png" });
	assert.deepEqual(pictureOf("docs/a.md", "../logo.png"), { path: "logo.png" });
	assert.deepEqual(pictureOf("docs/a.md", "/logo.png"), { path: "logo.png" });
	assert.deepEqual(pictureOf("a.md", "https://img.test/x.png"), { host: "img.test" });
	assert.deepEqual(pictureOf("a.md", "//img.test/x.png"), { host: "img.test" });
});

it("finds text in a file, around again from its end", () => {
	assert.deepEqual(foundIn("Words, words", "words"), [
		{ from: 0, to: 5, as: "found" },
		{ from: 7, to: 12, as: "found" },
	]);
	assert.equal(foundIn("words", "Words").length, 0);
	assert.deepEqual(nextFound(readme, { index: 0, at: 0 }, "words", 1), { index: 3, at: 4 });
	assert.deepEqual(nextFound(readme, { index: 4, at: 4 }, "words", 1), { index: 3, at: 4 });
	assert.deepEqual(nextFound(readme, { index: 3, at: 4 }, "words", -1), { index: 4, at: 4 });
	assert.equal(nextFound(readme, { index: 0, at: 0 }, "absent", 1), undefined);
});

it("finds functions and files by some of their letters", () => {
	const all = [
		{ key: "1", name: "placeOrder", file: "orders/place.go", node: "1" },
		{ key: "2", name: "place.go", file: "orders/place.go" },
		{ key: "3", name: "total", file: "money/total.go", node: "3" },
	];
	assert.deepEqual(
		matching(all, "plor").map(({ key }) => key),
		["1"],
	);
	assert.deepEqual(
		matching(all, "orders place").map(({ key }) => key),
		["1", "2"],
	);
	assert.equal(matching(all, "").length, 3);
});
