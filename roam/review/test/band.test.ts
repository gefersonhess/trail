import assert from "node:assert/strict";
import { it } from "node:test";
import { bandOf } from "../band.ts";
import type { TreeItem } from "../tree-rows.ts";

it("lays the calls of a function side by side, a line for each way down", () => {
	const names = [
		["main", 0],
		["serve", 1],
		["save", 2],
		["log", 2],
		["stop", 1],
		["test", 0],
	] as const;
	const items = names.map(
		([node, depth], index) => ({ kind: "row", path: 0, index, row: { node, depth } }) as unknown as TreeItem,
	);
	const drawn = bandOf(items, (i) => names[i]![0].length).map((line) =>
		line.reduce(
			(text, piece) => text.padEnd(piece.column) + ("rule" in piece ? piece.rule : names[piece.item]![0]),
			"",
		),
	);
	assert.deepEqual(drawn, ["main ─┬─ serve ─┬─ save", "      │         └─ log", "      └─ stop", "test"]);
});
