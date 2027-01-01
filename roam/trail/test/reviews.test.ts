import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtemp, realpath, rename, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, it } from "node:test";
import { BACKGROUND_CONTEXT as context, type SessionId, until } from "@earendil-works/pi-roam/v1";
import { ThisDevice } from "@earendil-works/pi-roam/v1/environments";
import { OneThing } from "@earendil-works/pi-roam/v1/server";
import { SessionWorkspace } from "@earendil-works/pi-roam/v1/sessions";
import { thingsStore } from "@earendil-works/pi-roam/v1/testing";
import type { DiscussionParts } from "../discussion-messages.ts";
import type { ListParts } from "../list-messages.ts";
import type { About, Answers, Marks, Outline, PageTarget, ToReviewPage } from "../review-messages.ts";
import { CLOSE_MOVED, CLOSE_REFUSED } from "../screen-messages.ts";
import { type Pi, piWithTrail, running, type Someone, Wire } from "./pi.ts";

let pi: Pi;
let folder: string;
let wires: Wire<ToReviewPage>[];
beforeEach(async () => {
	pi = await piWithTrail();
	wires = [];
	folder = await realpath(await mkdtemp(join(tmpdir(), "trail-review-")));
	const git = (...args: string[]) =>
		execFileSync("git", ["-c", "user.name=Ana", "-c", "user.email=ana@example.com", ...args], { cwd: folder });
	await writeFile(join(folder, "notes.txt"), "one\ntwo\n");
	git("init", "-q", "-b", "main");
	git("add", "-A");
	git("commit", "-qm", "start");
	await writeFile(join(folder, "notes.txt"), "one\n2\n");
});
afterEach(async () => {
	for (const { socket } of wires) socket.close();
	await pi.close();
	await rm(folder, { recursive: true, force: true });
	assert.deepEqual(running(), [], "trail ends with the Pi Roam server");
});

const sessionOf = async ({ principal }: Someone): Promise<SessionId> => {
	assert.ok(principal.kind === "person");
	const things = await thingsStore(pi.server.host, context);
	const machine = await pi.server.host.root(
		async (ctx) => until((await ctx.get(OneThing, { kind: ThisDevice.name })).thing, (thing) => thing !== "", ctx),
		context,
	);
	const by = { kind: "person", person: principal.person } as const;
	await things.setRole({ workspace: things.pi, party: by, role: "editor", source: by, by }, context);
	const made = await things.makeWorkspace(
		{
			workspace: things.pi,
			kind: SessionWorkspace.name,
			name: "Add tax",
			input: { shared: false, model: null, location: { kind: "folder", location: { machine, folder } } },
			by,
		},
		context,
	);
	return made as string as SessionId;
};

const open = async (someone: Someone, target: PageTarget, tab = "one") => {
	const wire = new Wire<ToReviewPage>(pi.server, someone.principal, await someone.review(tab, target));
	wires.push(wire);
	await wire.opened;
	return wire;
};

const part = <P extends About | Outline | Marks>(
	wire: Wire<ToReviewPage>,
	name: "about" | "outline" | "marks",
): P | undefined => wire.messages.findLast(({ parts }) => parts?.[name] !== undefined)?.parts?.[name] as P | undefined;

const ready = async (wire: Wire<ToReviewPage>): Promise<Outline> => {
	await wire.until(
		() => part<About>(wire, "about")?.status === "ready" && part(wire, "outline") !== undefined,
		() => `a ready review, last ${JSON.stringify(wire.messages.at(-1))}`,
	);
	return part<Outline>(wire, "outline")!;
};

let asked = 0;
const ask = async (wire: Wire<ToReviewPage>, method: string, params: object) => {
	const id = ++asked;
	wire.send({ call: { id, method, params } });
	const answer = () => wire.messages.find(({ result }) => result?.id === id)?.result;
	await wire.until(
		() => answer() !== undefined,
		() => `an answer to ${method}`,
	);
	return answer()!;
};

describe("a review", () => {
	it("is of the folder a session's agent works in, and answers the page", async () => {
		const ana = await pi.join("Ana");
		const wire = await open(ana, { session: await sessionOf(ana) });
		const { files, stops } = await ready(wire);
		assert.deepEqual(
			files.map(({ path, status }) => [path, status]),
			[["notes.txt", "modified"]],
		);
		assert.deepEqual(stops, [{ path: -1, row: -1, group: "unpathed", file: "notes.txt" }]);
		const { lines } = (await ask(wire, "lines", { path: "notes.txt" })).value as Answers["lines"];
		assert.deepEqual(
			lines.map(({ k, t }) => [k, t]),
			[
				["same", "one"],
				["del", "two"],
				["add", "2"],
			],
		);
		assert.match((await ask(wire, "nonsense", {})).error ?? "", /doesn't know this question/);
	});

	it("goes on where it was when the page comes back, and keeps what was seen", async () => {
		const ana = await pi.join("Ana");
		const session = await sessionOf(ana);
		const first = await open(ana, { session });
		const { files } = await ready(first);
		await ask(first, "seen", { hunks: files[0]!.hunks, seen: true });
		await first.until(
			() => part<Marks>(first, "marks")?.seen.length === 1,
			() => "the mark",
		);
		const again = await open(ana, { session });
		assert.equal(await first.closed, CLOSE_MOVED);
		await again.until(
			() => again.messages.length > 0,
			() => "its first message",
		);
		assert.equal(again.messages[0]?.parts?.about?.status, "ready");
		assert.deepEqual(part<Marks>(again, "marks")?.seen, files[0]!.hunks);
	});

	it("never shows a folder its person may not write to", async () => {
		const [ana, bruno] = [await pi.join("Ana"), await pi.join("Bruno")];
		const wire = await open(bruno, { session: await sessionOf(ana) });
		await wire.until(
			() => wire.messages.at(-1)?.end === true,
			() => "the end",
		);
		assert.match(wire.messages.at(-1)?.error ?? "", /no folder on this machine that you may write to/);
		assert.equal(part(wire, "outline"), undefined);
	});

	it("says why a pull request can't be opened", async () => {
		const ana = await pi.join("Ana");
		const wire = await open(ana, { pull: { host: "github.com", repo: "acme/shop", number: 7 } });
		await wire.until(
			() => part<About>(wire, "about")?.status === "failed",
			() => "the failure",
		);
		assert.match(part<About>(wire, "about")?.error ?? "", /token/);
	});

	it("opens a discussion, and says why GitHub doesn't show it", async () => {
		const ana = await pi.join("Ana");
		const wire = await open(ana, { discussion: { host: "github.com", repo: "acme/shop", number: 418 } });
		const problem = () =>
			(wire.messages.at(-1)?.parts as Partial<DiscussionParts> | undefined)?.discussion?.problem ?? "";
		await wire.until(
			() => problem() !== "",
			() => "the problem",
		);
		assert.match(problem(), /token/);
		assert.match((await ask(wire, "send", {})).error ?? "", /discussion/);
	});

	it("opens a review that failed anew, once its page comes back", async () => {
		const [ana, git] = [await pi.join("Ana"), join(folder, ".git")];
		const session = await sessionOf(ana);
		await rename(git, `${git}-away`);
		const wire = await open(ana, { session });
		await wire.until(
			() => part<About>(wire, "about")?.status === "failed",
			() => "the failure",
		);
		await rename(`${git}-away`, git);
		const { files } = await ready(await open(ana, { session }));
		assert.deepEqual(
			files.map(({ path }) => path),
			["notes.txt"],
		);
	});

	it("takes only questions", async () => {
		const ana = await pi.join("Ana");
		const session = await sessionOf(ana);
		for (const [i, message] of ['{"review":{"person":"bruno"}}', "nonsense", '{"call":{"id":1}}'].entries()) {
			const wire = await open(ana, { session }, `tab-${i}`);
			wire.socket.send(message);
			assert.equal(await wire.closed, CLOSE_REFUSED, message);
		}
	});

	it("opens again with the tokens its person has now", async () => {
		const ana = await pi.join("Ana");
		const wire = await open(ana, { pull: { host: "github.com", repo: "acme/shop", number: 7 } });
		await ana.saveToken("github.com", "github_pat_ana");
		assert.equal(await wire.closed, 1012);
	});
});

describe("the list of pull requests", () => {
	it("is each person's own, and follows what they change in it", async () => {
		const [ana, bruno] = [await pi.join("Ana"), await pi.join("Bruno")];
		const [hers, his] = [await open(ana, { list: true }), await open(bruno, { list: true })];
		const told = <P extends keyof ListParts>(wire: typeof hers, name: P) =>
			(wire.messages as { parts?: Partial<ListParts> }[]).findLast(({ parts }) => parts?.[name] !== undefined)
				?.parts?.[name] as ListParts[P] | undefined;
		for (const wire of [hers, his])
			await wire.until(
				() => told(wire, "list") !== undefined,
				() => "the list",
			);
		assert.deepEqual(told(hers, "list"), { pulls: [] });
		await ask(hers, "follow", { host: "github.com", repo: "acme/shop" });
		await ask(hers, "settings", { layout: "side-by-side" });
		const reposOf = (wire: typeof hers) => told(wire, "hosts")?.flatMap(({ repos }) => repos.map(({ name }) => name));
		assert.deepEqual(reposOf(hers), ["acme/shop"]);
		assert.deepEqual(reposOf(his), []);
		assert.equal(told(hers, "settings")?.layout, "side-by-side");

		const review = await open(ana, { session: await sessionOf(ana) });
		await ready(review);
		assert.equal(
			review.messages.findLast(({ parts }) => parts?.settings !== undefined)?.parts?.settings?.layout,
			"side-by-side",
		);
	});
});
