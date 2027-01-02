import assert from "node:assert/strict";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, it } from "node:test";
import {
	type Context,
	BACKGROUND_CONTEXT as context,
	type Reference,
	type ThingId,
	until,
	type WorkspaceId,
} from "@earendil-works/pi-roam/v1";
import { thingsStore } from "@earendil-works/pi-roam/v1/testing";
import type { ReviewTarget, ToReviewPage } from "../../trail/review-messages.ts";
import { fake, type Pi, piWithTrail, type Someone, Wire } from "../../trail/test/pi.ts";
import { MyReviews, ReviewKind } from "../contract.ts";

const PULL = { host: "github.com", repo: "acme/shop", number: 12 };

let pi: Pi;
beforeEach(async () => {
	pi = await piWithTrail({ review: true });
});
afterEach(() => pi.close());

const editor = async (name: string): Promise<Someone> => {
	const someone = await pi.join(name);
	assert.ok(someone.principal.kind === "person");
	const things = await thingsStore(pi.server.host, context);
	const by = { kind: "person", person: someone.principal.person } as const;
	await things.setRole({ workspace: things.pi, party: by, role: "editor", source: by, by }, context);
	return someone;
};
const reviewsOf = ({ client }: Someone) => {
	const call = <T>(run: (mine: Reference<typeof MyReviews>, ctx: Context) => Promise<T>): Promise<T> =>
		client.root(async (ctx) => run(await ctx.get(MyReviews, {}), ctx), context);
	return {
		open: (target: ReviewTarget, name = "#12 acme/shop") => call((mine, ctx) => mine.open({ target, name }, ctx)),
		tell: (told: { thing: ThingId; name: string; seen: number; total: number; over?: boolean }) =>
			call((mine, ctx) =>
				mine.tell({ over: false, waiting: 0, drafts: 0, suggested: 0, sent: false, ...told }, ctx),
			),
		remove: (thing: ThingId) => call((mine, ctx) => mine.remove({ thing }, ctx)),
		list: (count: number) => call((mine, ctx) => until(mine.reviews, (now) => now.length === count, ctx)),
		target: ({ workspace, thing }: { workspace: WorkspaceId; thing: ThingId }) =>
			client.root(async (ctx) => (await ctx.get(ReviewKind.contract, { workspace, thing })).target?.value, context),
	};
};

describe("a person's reviews", () => {
	it("has one of each pull request, also when asked twice at once", async () => {
		const ana = reviewsOf(await editor("Ana"));
		const [one, two] = await Promise.all([
			ana.open({ pull: PULL }),
			ana.open({ pull: { ...PULL, repo: "Acme/Shop" } }),
		]);
		assert.deepEqual(one, two);
		const other = await ana.open({ pull: { ...PULL, number: 13 } }, "#13 acme/shop");
		assert.equal(other.workspace, one.workspace);
		assert.deepEqual(
			(await ana.list(2)).map(({ name }) => name),
			["#13 acme/shop", "#12 acme/shop"],
		);
		assert.deepEqual(await ana.target(one), { pull: PULL });
	});

	it("shows what its page told of it, until its pull request is merged", async () => {
		const ana = reviewsOf(await editor("Ana"));
		const { thing } = await ana.open({ pull: PULL });
		await ana.tell({ thing, name: "#12 Retry failed payments", seen: 3, total: 9 });
		const [told] = await ana.list(1);
		assert.deepEqual([told?.name, told?.seen, told?.total], ["#12 Retry failed payments", 3, 9]);
		await ana.tell({ thing, name: "#12 Retry failed payments", seen: 3, total: 9, over: true });
		await ana.list(0);
	});

	it("is nobody else's", async () => {
		const [ana, bruno] = [reviewsOf(await editor("Ana")), reviewsOf(await editor("Bruno"))];
		const place = await ana.open({ pull: PULL });
		assert.deepEqual(await bruno.list(0), []);
		await assert.rejects(bruno.target(place));
		await bruno.remove(place.thing);
		await ana.list(1);
	});

	it("goes when it is removed, and can be opened again", async () => {
		const ana = reviewsOf(await editor("Ana"));
		const { thing } = await ana.open({ pull: PULL });
		await ana.remove(thing);
		await ana.list(0);
		assert.notEqual((await ana.open({ pull: PULL })).thing, thing);
		await ana.list(1);
	});

	it("is only for who may make something in this Pi", async () => {
		const ana = reviewsOf(await pi.join("Ana"));
		await assert.rejects(ana.open({ pull: PULL }), /its owner can make you an editor/);
	});
});

describe("the chat of a pull request from before its review", () => {
	const PATH = process.env.PATH;
	const TRAIL = `#!${process.execPath}
require("node:readline").createInterface({ input: process.stdin }).on("line", (text) => {
	const { screen, call, discussed } = JSON.parse(text);
	if (call !== undefined) console.log(JSON.stringify({ screen, discuss: { ...call.params, id: call.id } }));
	if (discussed !== undefined) console.log(JSON.stringify({ screen, result: { id: discussed.id, value: discussed.session } }));
});
`;
	let folder: string;
	beforeEach(async () => {
		folder = await mkdtemp(join(tmpdir(), "trail-review-checkout-"));
		await fake("trail", TRAIL);
	});
	afterEach(async () => {
		process.env.PATH = PATH;
		await rm(folder, { recursive: true, force: true });
	});

	const discuss = async (someone: Someone, tab: string) => {
		const address = await someone.review(tab, { pull: PULL });
		const wire = new Wire<ToReviewPage>(pi.server, someone.principal, address);
		await wire.opened;
		const params = { ...PULL, title: "Retry", url: "", head: "abc123", about: "", material: "", text: "", folder };
		wire.send({ call: { id: 1, method: "chat", params } });
		const chat = () => wire.messages.find(({ result }) => result?.id === 1)?.result?.value;
		await wire.until(
			() => chat() !== undefined,
			() => "a chat",
		);
		wire.socket.close();
		return chat();
	};

	it("moves beside the review, and stays the only one", async () => {
		const ana = await editor("Ana");
		const before = await discuss(ana, "before");
		const { workspace: shelf } = await reviewsOf(ana).open({ pull: PULL });
		const things = await thingsStore(pi.server.host, context);
		assert.deepEqual(
			(await things.children(shelf, context)).map(({ workspace }) => workspace),
			[before],
		);
		assert.equal(await discuss(ana, "after"), before);
	});
});
