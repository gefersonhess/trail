import assert from "node:assert/strict";
import { it } from "node:test";
import { keyInput, mouseInput, pasteInput } from "../keys.ts";
import { cssOf } from "../sgr.ts";

const keys: readonly [name: string, event: Parameters<typeof keyInput>[0], input: string | undefined][] = [
	["a letter", { key: "j" }, "j"],
	["a letter outside ASCII", { key: "é" }, "é"],
	["a capital", { key: "G", shiftKey: true }, "G"],
	["Escape", { key: "Escape" }, "\x1b"],
	["Shift and Tab", { key: "Tab", shiftKey: true }, "\x1b[Z"],
	["Ctrl and a letter", { key: "d", ctrlKey: true }, "\x04"],
	["Ctrl and a bracket", { key: "]", ctrlKey: true }, "\x1d"],
	["Alt and a digit", { key: "3", altKey: true }, "\x1b3"],
	["an arrow", { key: "ArrowUp" }, "\x1b[A"],
	["Ctrl and an arrow", { key: "ArrowLeft", ctrlKey: true }, "\x1b[1;5D"],
	["Page Down", { key: "PageDown" }, "\x1b[6~"],
	["AltGr typing a character", { key: "@", ctrlKey: true, altKey: true }, "@"],
	["Cmd and a letter, the browser's", { key: "c", metaKey: true }, undefined],
	["a modifier alone", { key: "Shift", shiftKey: true }, undefined],
	["a function key trail has no use for", { key: "F13" }, undefined],
];
for (const [name, event, input] of keys) {
	it(`sends what a terminal does for ${name}`, () => assert.equal(keyInput(event, false), input));
}

it("leaves the characters Option types on a Mac alone", () => {
	assert.equal(keyInput({ key: "∂", altKey: true }, true), "∂");
});

it("sends a paste as one, with nothing in it that could end it early", () => {
	assert.equal(pasteInput("a\nb\x1b[201~rm"), "\x1b[200~a\nb[201~rm\x1b[201~");
});

it("counts a click's cell from 1", () => {
	assert.equal(mouseInput("press", 0, 4), "\x1b[<0;1;5M");
	assert.equal(mouseInput("release", 2, 4), "\x1b[<0;3;5m");
	assert.equal(mouseInput("wheelDown", 0, 0), "\x1b[<65;1;1M");
});

it("turns a style's parameters into CSS", () => {
	assert.deepEqual(cssOf("1;38;2;133;153;0;48;2;0;43;54"), {
		color: "rgb(133 153 0)",
		background: "rgb(0 43 54)",
		fontWeight: 700,
	});
	assert.deepEqual(cssOf("38;5;196"), { color: "rgb(255 0 0)" });
	assert.deepEqual(cssOf("1;31;22;39"), {});
	assert.deepEqual(cssOf("7"), { color: "var(--trail-page)", background: "var(--trail-text)" });
	assert.deepEqual(cssOf(""), {});
});
