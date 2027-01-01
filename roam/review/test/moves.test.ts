import assert from "node:assert/strict";
import { describe, it } from "node:test";
import type { Outline } from "../../trail/review-messages.ts";
import { again, howNext, into, type Nav, out, renewed, START, step, unseen, ways } from "../moves.ts";
import { shop, shopFiles } from "./shop.ts";

const { outline } = shop;
const ground = { outline, files: shopFiles, seen: new Set<string>() };
const id = (name: string) => `go:main.${name}`;
const short = (nav: Nav) => nav.here?.node?.replace("go:main.", "") ?? nav.here?.file;
const route = (nav: Nav) => nav.here?.route.map((node) => node.replace("go:main.", "")).join(" > ");
const go = (times: number, from = START) => {
	let nav = from;
	for (let i = 0; i < times; i++) nav = step(nav, ground, 1);
	return nav;
};

const NUMBERED = [
	"placeOrder",
	"charge",
	"backoff",
	"refund",
	"ErrPaymentFailed",
	"RetryConfig",
	"payments_test.go",
	"docs/orders.md",
	"CHANGELOG.md",
	"payments.go",
];

describe("the next and the previous change", () => {
	it("go through the numbers and back the same way", () => {
		let nav = START;
		const [there, back]: [unknown[], unknown[]] = [[], []];
		for (const _ of NUMBERED) {
			nav = step(nav, ground, 1);
			there.push(short(nav));
		}
		for (const _ of NUMBERED) {
			back.push(short(nav));
			nav = step(nav, ground, -1);
		}
		assert.deepEqual(there, NUMBERED);
		assert.deepEqual(back, NUMBERED.toReversed());
		assert.equal(nav.say, "This is the first one.");
	});

	it("never skip what was seen", () => {
		const seen = new Set(Object.keys(outline.hunks));
		const nav = step(step(START, { ...ground, seen }, 1), { ...ground, seen }, 1);
		assert.equal(short(nav), "charge");
	});

	it("land on the function's name", () => {
		const { here } = go(2);
		assert.deepEqual([here?.line, here?.at], [25, 5]);
	});

	it("say who calls a function on another branch, and where they were", () => {
		const nav = go(4);
		assert.equal(nav.say, "backoff does not call this. You are on another branch: handleRefund calls refund.");
		assert.equal(nav.was, id("backoff"));
		assert.equal(go(2).say, "");
	});

	it("say when the functions end, and when everything does", () => {
		assert.equal(go(5).say, "Next are the types that changed.");
		assert.equal(go(7).say, "Next are the tests and files outside the paths.");
		assert.equal(go(11).say, "That was the last one. 10 not seen yet, ]u goes to the next.");
		assert.equal(short(go(11)), "payments.go");
	});

	it("start from where the tree shows an unchanged function", () => {
		const renew = out(go(2), ground, 2);
		assert.equal(short(renew), "renew");
		assert.equal(short(step(renew, ground, -1)), "refund");
		assert.equal(short(step(renew, ground, 1)), "ErrPaymentFailed");
	});
});

describe("what the line above says of the next change", () => {
	const how = (times: number) => howNext(outline, go(times).here!, outline.stops[times]!);
	it("is how it hangs together with this one", () => {
		assert.deepEqual(
			[how(1), how(2), how(3), how(4), how(6)],
			["called here", "called here", "another branch", "a type", "a file"],
		);
	});
});

describe("into a call and out to the caller", () => {
	it("goes to the next line with a call, then in, then back out to that line", () => {
		const placeOrder = go(1);
		const onCall = into(placeOrder, ground, 1);
		assert.deepEqual([short(onCall), onCall.here?.line, onCall.here?.at], ["placeOrder", 17, 11]);
		const inside = into(onCall, ground, 1);
		assert.equal(route(inside), "main > handleOrder > placeOrder > charge");
		const outside = out(inside, ground, 1);
		assert.deepEqual([short(outside), outside.here?.line, outside.here?.at], ["placeOrder", 17, 11]);
	});

	it("says so when there is no call left, or no caller", () => {
		assert.equal(into(go(3), ground, 1).say, "No more calls into the path from here.");
		const main = out(out(go(1), ground, 1), ground, 1);
		assert.equal(short(main), "main");
		assert.equal(out(main, ground, 1).say, "main is where this path starts.");
	});

	it("goes to the second caller when asked, and remembers coming in from there", () => {
		const charge = go(2);
		assert.deepEqual(ways(outline, charge.here), [id("placeOrder"), id("renew")]);
		const renew = out(charge, ground, 2);
		assert.deepEqual([short(renew), renew.here?.line, route(renew)], ["renew", 11, "main > renewAll > renew"]);
		const again = into(renew, ground, 1);
		assert.equal(route(again), "main > renewAll > renew > charge");
		assert.equal(again.say, "You came in from renew. placeOrder calls charge too.");
		assert.deepEqual(ways(outline, again.here), [id("renew"), id("placeOrder")]);
	});
});

describe("back and forward", () => {
	it("return to the exact line", () => {
		const first = go(1);
		const moved = { ...first, here: { ...first.here!, line: 21, at: 3 } };
		const there = step(moved, ground, 1);
		const back = again(there, "back");
		assert.deepEqual([back.here?.line, back.here?.at], [21, 3]);
		assert.equal(short(again(back, "forward")), "charge");
		assert.equal(again(again(back, "back"), "back").say, "This is where you started.");
		assert.equal(again(there, "forward").say, "Nothing to go forward to.");
	});
});

describe("the next one not seen", () => {
	it("skips what was seen, and starts over at the end", () => {
		const seen = new Set(Object.keys(outline.hunks));
		for (const hunk of outline.nodes[id("refund")]!.hunks) seen.delete(hunk);
		const at = { ...ground, seen };
		assert.equal(short(unseen(go(1), at)), "refund");
		assert.equal(short(unseen(go(10), at)), "refund");
		assert.equal(
			unseen(go(1), { ...ground, seen: new Set(Object.keys(outline.hunks)) }).say,
			"You have seen everything.",
		);
	});
});

describe("a newer version", () => {
	it("keeps the line in its function when the function moved", () => {
		const charge = outline.nodes[id("charge")]!;
		const now: Outline = {
			...outline,
			nodes: {
				...outline.nodes,
				[id("charge")]: { ...charge, lines: [charge.lines[0] + 10, charge.lines[1] + 10] },
			},
		};
		const at = go(2);
		const moved = { ...at, here: { ...at.here!, line: 30 } };
		assert.equal(renewed(moved, outline, now).here?.line, 40);
	});

	it("goes to the overview when what they read is gone", () => {
		const now: Outline = { ...outline, nodes: {}, files: [], paths: [], stops: [] };
		const nav = renewed(go(2), outline, now);
		assert.equal(nav.here, undefined);
		assert.match(nav.say, /not part of the change any more/);
	});
});
