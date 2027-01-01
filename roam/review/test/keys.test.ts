import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { type Pressed, press } from "../keys.ts";

type Key = { key: string; ctrlKey?: boolean; altKey?: boolean; metaKey?: boolean; altGraph?: boolean };
const type = (...keys: (string | Key)[]): Pressed => {
	let typed: Pressed = { typed: "" };
	for (const one of keys) {
		const { altGraph = false, ...key } = typeof one === "string" ? { key: one } : one;
		const event = { ctrlKey: false, altKey: false, metaKey: false, getModifierState: () => altGraph, ...key };
		typed = press(typed?.typed ?? "", event);
	}
	return typed;
};
const does = (command: string, count?: number) => ({ typed: "", command, count });

describe("the keys of a review", () => {
	it("take a count and several characters", () => {
		assert.deepEqual(type("]"), { typed: "]" });
		assert.deepEqual(type("]", "s"), does("nextStop"));
		assert.deepEqual(type("2", "[", "["), does("out", 2));
		assert.deepEqual(type("1", "0", "j"), does("down", 10));
		assert.deepEqual(type("0"), does("lineStart"));
		assert.deepEqual(type({ key: "o", ctrlKey: true }), does("back"));
		assert.deepEqual(type("Tab"), does("tree"));
		assert.deepEqual(type("ArrowUp"), does("up"));
	});

	it("go by the character typed, whatever a layout needs for it", () => {
		const german = { key: "]", altGraph: true };
		const windows = { key: "]", ctrlKey: true, altKey: true };
		assert.deepEqual(type(german, "s"), does("nextStop"));
		assert.deepEqual(type(windows, windows), does("into"));
	});

	it("drop a start that leads nowhere", () => {
		assert.deepEqual(type("]", "j"), does("down"));
		assert.deepEqual(type("]", "Escape"), { typed: "" });
	});

	it("leave the browser and Pi Roam theirs", () => {
		assert.equal(type({ key: "k", metaKey: true }), undefined);
		assert.equal(type({ key: "k", ctrlKey: true }), undefined);
		assert.equal(type("F5"), undefined);
		assert.equal(type("Shift"), undefined);
	});
});
