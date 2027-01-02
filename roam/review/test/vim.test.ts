import assert from "node:assert/strict";
import { it } from "node:test";
import { Vim } from "../vim.ts";

const NAMED: Readonly<Record<string, string>> = { esc: "Escape", cr: "Enter", bs: "Backspace", "c-r": "ctrl+r" };

/** Types keys, doing what the browser does with those the box leaves to it. */
function press(vim: Vim, keys: string): void {
	for (const [typed] of keys.matchAll(/<[a-z-]+>|./gsu)) {
		const key = NAMED[typed.slice(1, -1)] ?? typed;
		if (vim.key(key) || vim.mode !== "insert") continue;
		const at = vim.selection[0];
		if (key === "Backspace") vim.take(vim.text.slice(0, at - 1) + vim.text.slice(at), at - 1);
		else vim.take(vim.text.slice(0, at) + key + vim.text.slice(at), at + key.length);
	}
}

/** What each does from normal mode at the top, as in internal/tui/vim. | in the last is the cursor. */
const CASES = [
	["i", "abc", "lix", "ax|bc"],
	["a", "abc", "ax", "ax|bc"],
	["I goes to the indent", "  abc", "$Ix", "  x|abc"],
	["A", "abc", "Ax", "abcx|"],
	["o", "a\nb", "ox", "a\nx|\nb"],
	["O", "a\nb", "jOx", "a\nx|\nb"],
	["esc steps back onto a character", "", "iabc<esc>", "ab|c"],
	["x", "abc", "x", "|bc"],
	["3x", "abcd", "3x", "|d"],
	["x at the end steps back", "abc", "$x", "a|b"],
	["x on an empty line", "", "x", "|"],
	["dd", "a\nb\nc", "jdd", "a\n|c"],
	["3dd", "a\nb\nc\nd", "3dd", "|d"],
	["dd past the end", "a\nb", "j5dd", "|a"],
	["dd on the only line", "abc", "dd", "|"],
	["dd p moves a line down", "a\nb", "ddp", "b\n|a"],
	["yy p", "a\nb", "yyp", "a\n|a\nb"],
	["yy P", "a\nb", "jyyP", "a\n|b\nb"],
	["yy 2p", "a", "yy2p", "a\n|a\na"],
	["p with nothing yanked", "a", "p", "|a"],
	["dw", "one two", "dw", "|two"],
	["d2w", "one two three", "d2w", "|three"],
	["2dw", "one two three", "2dw", "|three"],
	["dw keeps the line break", "one two\nthree", "wdw", "one| \nthree"],
	["dw before an indented line", "one\n  two", "dw", "|\n  two"],
	["dw stops at punctuation", "a.b", "dw", "|.b"],
	["de", "one two", "de", "| two"],
	["db", "one two", "wdb", "|two"],
	["d$ and p", "one two", "wDp", "one tw|o"],
	["d0", "one two", "wd0", "|two"],
	["dG", "a\nb\nc", "jdG", "|a"],
	["dgg", "a\nb\nc", "jdgg", "|c"],
	["dj", "a\nb\nc", "dj", "|c"],
	["dj on the last line", "a\nb", "jdj", "a\n|b"],
	["dk", "a\nb\nc", "jdk", "|c"],
	["cw leaves the space", "one two", "cwx", "x| two"],
	["c2w", "one two three", "c2wx", "x| three"],
	["cw on a one-letter word", "a b", "cwx", "x| b"],
	["cc", "a\nb\nc", "jccx", "a\nx|\nc"],
	["C", "one two", "wCx", "one x|"],
	["yw P", "one two", "ywP", "one| one two"],
	["y on the last lines keeps the cursor column", "abc", "llyy", "ab|c"],
	["u takes back a whole insert", "a", "Abc<esc>u", "|a"],
	["u after cw", "one two", "cwx<esc>u", "|one two"],
	["u u ctrl+r", "a\nb\nc", "dddduu<c-r>", "|b\nc"],
	["a new change forgets the redo", "abc", "xux<c-r>", "|bc"],
	["u with nothing to undo", "a", "u", "|a"],
	["w", "one two\n\nthree", "ww", "one two\n|\nthree"],
	["b", "one two\nthree", "jb", "one |two\nthree"],
	["e", "one two", "ee", "one tw|o"],
	["e on the last word", "one", "eee", "on|e"],
	["^", "  a b", "$^", "  |a b"],
	["j keeps the column past a short line", "abc\n\nabc", "lljj", "abc\n\nab|c"],
	["$ then j stays at the end", "a\nabc", "$j", "a\nab|c"],
	["2G", "a\nb\nc", "2G", "a\n|b\nc"],
	["v d", "abcd", "lvld", "a|d"],
	["v backwards", "abcd", "$vhd", "a|b"],
	["v across lines", "abc\ndef", "lvjd", "a|f"],
	["v c", "abcd", "vlcx", "x|cd"],
	["v y p", "ab cd", "vly$p", "ab cda|b"],
	["V d", "a\nb\nc", "Vjd", "|c"],
	["V c", "a\nb\nc", "Vjcx", "x|\nc"],
	["V y P", "a\nb", "VyjP", "a\n|a\nb"],
	["v V switches", "abc\nd", "lvVd", "|d"],
	["v esc", "abc", "vl<esc>x", "a|c"],
	["esc drops a half-typed command", "a\nb", "d<esc>d", "|a\nb"],
	["an unknown motion drops the operator", "abc", "dzx", "|bc"],
	["insert: enter and backspace join", "ab", "a<cr><bs>x", "ax|b"],
	["accents and emoji are one character", "é🙂x", "lx", "é|x"],
	["o keeps the line's indent", "\ta", "ox", "\ta\n\tx|"],
	["enter keeps the line's indent", "  a", "A<cr>x", "  a\n  x|"],
] as const;

for (const [name, text, keys, want] of CASES) {
	it(name, () => {
		const vim = new Vim(text);
		press(vim, "<esc>gg0");
		press(vim, keys);
		const at = vim.selection[0];
		assert.equal(`${vim.text.slice(0, at)}|${vim.text.slice(at)}`, want);
	});
}

it("covers what is selected, as a text area counts", () => {
	const vim = new Vim("one\ntwo");
	vim.edit();
	press(vim, "gg0vj");
	assert.deepEqual(vim.selection, [0, 5]);
	press(vim, "V");
	assert.deepEqual(vim.selection, [0, 7]);
});

it("leaves the keys it has no use for to the page", () => {
	const vim = new Vim("a");
	assert.equal(vim.key("q"), false);
	assert.equal(vim.key("Escape"), true);
	assert.equal(vim.key("Escape"), false);
	assert.equal(vim.key("d"), true);
	assert.equal(vim.key("Escape"), true);
});

it("adds lines under the cursor's as one change", () => {
	const vim = new Vim("one\ntwo");
	vim.edit();
	press(vim, "gg");
	vim.addLines("[\n\ta\n]", 1);
	assert.equal(vim.text, "one\n[\n\ta\n]\ntwo");
	press(vim, "u");
	assert.equal(vim.text, "one\ntwo");
});
