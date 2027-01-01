import assert from "node:assert/strict";
import { it } from "node:test";
import { Discussed } from "../../trail/own.ts";
import { answerTo, type Entry } from "../answers.ts";

const asked = (ask: string): Entry => ({
	kind: Discussed.kind,
	data: { drawn: { ask } },
	model: [{ role: "user", content: [{ type: "text", text: "Why?" }] }],
});
const said = (text: string, stopReason: string): Entry => ({
	kind: "pi.assistant",
	model: [{ role: "assistant", content: [{ type: "text", text }], stopReason }],
});

const cases: readonly (readonly [string, readonly Entry[], boolean, ReturnType<typeof answerTo>])[] = [
	[
		"the words the agent ended with",
		[asked("a"), said("Let me look.", "toolUse"), said("Yes.", "stop")],
		false,
		{ answer: "Yes." },
	],
	["nothing while the agent works", [asked("a"), said("Let me look.", "toolUse")], true, undefined],
	[
		"one answer to two questions it read together",
		[asked("b"), asked("a"), said("Both.", "stop")],
		false,
		{ answer: "Both." },
	],
	["not the answer to an older question", [asked("b"), said("Old.", "stop"), asked("a")], true, undefined],
	["a failure once the agent stopped", [asked("a"), said("", "error")], false, { failed: true }],
	["nothing yet while it tries again", [asked("a"), said("", "error")], true, undefined],
	[
		"a failure when the next question came first",
		[asked("a"), said("", "aborted"), asked("b"), said("B.", "stop")],
		false,
		{ failed: true },
	],
	["a failure when the question is not there", [asked("b"), said("B.", "stop")], false, { failed: true }],
	["nothing from a chat that is still loading", [], false, undefined],
];
for (const [name, entries, isRunning, want] of cases) {
	it(`reads ${name}`, () => assert.deepEqual(answerTo(entries, "a", isRunning), want));
}
