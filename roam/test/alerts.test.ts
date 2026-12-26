import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, it } from "node:test";
import { BACKGROUND_CONTEXT as context, Request, type RequestId, RequestInbox } from "@earendil-works/pi-roam/v1";
import { type TestThings, thingsStore } from "@earendil-works/pi-roam/v1/testing";
import { fake, type Pi, piWithTrail, type Someone } from "./pi.ts";

const PATH = process.env.PATH ?? "";

/** Says that as many reviews need a person as their token says, all of them news. */
const TRAIL = `#!${process.execPath}
const { createInterface } = require("node:readline");
const say = (line) => console.log(JSON.stringify(line));
createInterface({ input: process.stdin }).on("line", (text) => {
	const { screen, follow } = JSON.parse(text);
	if (follow === undefined) return;
	say({ screen, waiting: { count: 0, first: [] } });
	const count = Number(follow.tokens[0].token);
	const first = [{ name: "acme/shop#7", title: "Add tax", reason: "review requested" }];
	say({ screen, waiting: { count, first, news: true } });
	process.stdin.on("end", () => say({ screen, waiting: { count, first } }));
});
`;

let pi: Pi;
let things: TestThings;
let ana: Someone;
beforeEach(async () => {
	await fake("trail", TRAIL);
	pi = await piWithTrail();
	things = await thingsStore(pi.server.host, context);
	ana = await pi.join("Ana");
	assert.ok(ana.principal.kind === "person");
	const by = { kind: "person", person: ana.principal.person } as const;
	await things.setRole({ workspace: things.pi, party: by, role: "viewer", source: by, by }, context);
});
afterEach(async () => {
	process.env.PATH = PATH;
	await pi.close();
});

const rows = (someone: Someone) =>
	someone.client.root(
		async (ctx) => (await (await ctx.get(RequestInbox, {})).actionablePage({ limit: 10 }, ctx)).rows,
		context,
	);
const soon = async (what: string, done: () => Promise<boolean>) => {
	const late = Date.now() + 20_000;
	while (!(await done())) {
		if (Date.now() > late) throw new Error(`never came: ${what}`);
		await new Promise((resolve) => setTimeout(resolve, 50));
	}
};
const oneRow = async (): Promise<RequestId> => {
	await soon("a row", async () => (await rows(ana)).length === 1);
	return (await rows(ana))[0]!.request;
};

describe("the inbox row", () => {
	it("lets Pi Roam go on when trail still speaks while the plugin stops", async () => {
		await ana.saveToken("github.com", "3");
		await oneRow();
		await pi.close();
		await new Promise((resolve) => setTimeout(resolve, 200));
	});

	it("is one at a time, and counts up", async () => {
		await ana.saveToken("github.com", "3");
		const row = await oneRow();
		await ana.saveToken("github.com", "4");
		await soon("4", async () => (await ana.waiting()).count === 4);
		assert.deepEqual((await ana.waiting()).first[0]?.name, "acme/shop#7");
		assert.equal(await oneRow(), row);
	});

	it("closes when they look at the reviews, and comes back with news", async () => {
		await ana.saveToken("github.com", "3");
		const row = await oneRow();
		await ana.sawReviews();
		await soon("no row", async () => (await rows(ana)).length === 0);
		await ana.saveToken("github.com", "4");
		assert.notEqual(await oneRow(), row);
	});

	it("stays away until tomorrow when they ask", async () => {
		await ana.saveToken("github.com", "3");
		const request = await oneRow();
		await ana.client.root(
			async (ctx) => (await ctx.get(Request, { request })).answer?.({ answer: { tomorrow: true } }, ctx),
			context,
		);
		await ana.saveToken("github.com", "4");
		await soon("4", async () => (await ana.waiting()).count === 4);
		await new Promise((resolve) => setTimeout(resolve, 500));
		assert.equal((await rows(ana)).length, 0);
	});

	it("is not raised when nothing needs them", async () => {
		await ana.saveToken("github.com", "0");
		await new Promise((resolve) => setTimeout(resolve, 1_000));
		assert.equal((await rows(ana)).length, 0);
	});
});
