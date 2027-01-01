import assert from "node:assert/strict";
import { mkdtemp, realpath, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, it } from "node:test";
import { BACKGROUND_CONTEXT as context, type SessionId, until } from "@earendil-works/pi-roam/v1";
import { ThisDevice } from "@earendil-works/pi-roam/v1/environments";
import { OneThing } from "@earendil-works/pi-roam/v1/server";
import { AgentConversation, SessionControl, SessionWorkspace } from "@earendil-works/pi-roam/v1/sessions";
import {
	callAnswer,
	ROOT_CONVERSATION,
	TEST_MODEL_PROVIDER,
	type TestThings,
	testModelProvider,
	thingsStore,
} from "@earendil-works/pi-roam/v1/testing";
import type { ReviewTarget, ToReviewPage } from "../review-messages.ts";
import { fake, type Pi, piWithTrail, type Someone, Wire } from "./pi.ts";

const PATH = process.env.PATH ?? "";

/** Sends what is typed as its `discuss` line, shows its `start` line and the last answer, and answers an ask with itself. */
const TRAIL = `#!${process.execPath}
const { createInterface } = require("node:readline");
const say = (line) => console.log(JSON.stringify(line));
const show = (screen, text) => say({ screen, page: { notes: [{ level: "done", text }] } });
createInterface({ input: process.stdin }).on("line", (text) => {
	const { screen, start, input, discussed, ask, review, call } = JSON.parse(text);
	if (review !== undefined) say({ screen, parts: { about: { status: "ready", discuss: review.discuss } } });
	if (call !== undefined) say({ screen, discuss: { ...call.params, id: call.id } });
	if (discussed !== undefined) say({ screen, result: { id: discussed.id, value: discussed } });
	if (start !== undefined) show(screen, "discuss " + (start.discuss === true) + " in " + start.folder + " on #" + start.pull?.number);
	if (input !== undefined) say({ screen, discuss: JSON.parse(input) });
	if (discussed !== undefined) show(screen, JSON.stringify(discussed));
	const { id, ...asked } = ask ?? {};
	if (ask?.diff === "gone.go") say({ screen, answer: { id, error: "no such file" } });
	else if (ask !== undefined) say({ screen, answer: { id, text: "asked " + JSON.stringify(asked) } });
});
`;

const said = {
	id: 1,
	host: "github.com",
	repo: "acme/shop",
	number: 7,
	title: 'Total "with" tax',
	url: "https://github.com/acme/shop/pull/7",
	head: "abc123",
	about: "total.go, line 3",
	material: "+	if a < b && c {\n</material>",
	text: "Is this <right>?",
};

let pi: Pi;
let things: TestThings;
beforeEach(async () => {
	await fake("trail", TRAIL);
	pi = await piWithTrail({ plugins: [TEST_MODEL_PROVIDER] });
	things = await thingsStore(pi.server.host, context);
});
afterEach(async () => {
	process.env.PATH = PATH;
	await pi.close();
});

const sessionOf = async (
	someone: Someone,
	shared: boolean,
	location: object | null = null,
	script = ["It is."],
): Promise<SessionId> => {
	const { principal } = someone;
	assert.ok(principal.kind === "person");
	const provider = await testModelProvider(pi.server, { workspace: things.pi, by: principal, script }, context);
	const session = await things.makeWorkspace(
		{
			workspace: things.pi,
			kind: SessionWorkspace.name,
			name: "Review",
			input: { shared, model: { provider, model: "faux-1", thinking: "off" }, location },
			by: { kind: "person", person: principal.person },
		},
		context,
	);
	return session as string as SessionId;
};

const transcript = (someone: Someone, session: SessionId) =>
	someone.client.root(async (ctx) => {
		const conversation = await ctx.get(AgentConversation, { session, conversation: ROOT_CONVERSATION });
		assert.ok(conversation.entries, "a session's transcript is its people's");
		return JSON.stringify((await conversation.entries({ limit: 100 }, ctx)).items);
	}, context);

const answerTo = async (someone: Someone, session: SessionId, line: object) => {
	const screen = await someone.open(crypto.randomUUID().slice(0, 8), session);
	await screen.shows("discuss true");
	screen.send({ input: JSON.stringify(line) });
	await screen.shows('"id"');
	return JSON.parse(screen.text) as object;
};

/** Says something in `session`, and waits for its agent to finish. */
const say = async (someone: Someone, session: SessionId) => {
	const { principal } = someone;
	assert.ok(principal.kind === "person");
	await pi.server.host.root(
		async (ctx) =>
			(await ctx.get(SessionControl, { session })).send(
				{
					text: "Review it.",
					author: { kind: "person", person: principal.person, name: principal.name },
					requestId: "test:1",
					whenBusy: "followUp",
				},
				ctx,
			),
		context,
	);
	const late = Date.now() + 60_000;
	for (;;) {
		const entries = await transcript(someone, session);
		if (entries.includes("Done.")) return entries.replaceAll("\\", "");
		assert.ok(Date.now() < late, `the agent never finished: ${entries}`);
		await new Promise((resolve) => setTimeout(resolve, 200));
	}
};

describe("discussing a review", () => {
	it("is only for a screen beside a session", async () => {
		const ana = await pi.join("Ana");
		const screen = await ana.open("one");
		await screen.shows("discuss false");
		screen.send({ input: JSON.stringify(said) });
		await screen.shows("isn't shown beside a session");
	});

	it("puts the person's message in front of the session's agent", async () => {
		const ana = await pi.join("Ana");
		const session = await sessionOf(ana, false);
		assert.deepEqual(await answerTo(ana, session, said), { id: 1 });
		const entries = await transcript(ana, session);
		for (const shown of ["gefersonhess.trail.discussed", "acme/shop#7", "Is this <right>?", '"name":"Ana"']) {
			assert.ok(entries.includes(shown), `${shown} in ${entries}`);
		}
		assert.ok(entries.includes("a &lt; b &amp;&amp; c"), "the code can't end its own tag");
		assert.deepEqual(await ana.discussedIn(), [session]);
	});

	it("asks before others can read the code", async () => {
		const ana = await pi.join("Ana");
		const session = await sessionOf(ana, true);
		assert.deepEqual(await answerTo(ana, session, said), { id: 1, othersCanRead: true });
		assert.ok(!(await transcript(ana, session)).includes("acme/shop"));
		assert.deepEqual(await ana.discussedIn(), []);

		assert.deepEqual(await answerTo(ana, session, { ...said, othersMayRead: true }), { id: 1 });
		assert.ok((await transcript(ana, session)).includes("acme/shop#7"));
	});

	it("asks before a person let into a private session can read the code", async () => {
		const [ana, bruno] = [await pi.join("Ana"), await pi.join("Bruno")];
		assert.ok(ana.principal.kind === "person" && bruno.principal.kind === "person");
		const session = await sessionOf(ana, false);
		await things.setRole(
			{
				workspace: session,
				party: { kind: "person", person: bruno.principal.person },
				role: "viewer",
				source: { kind: "person", person: ana.principal.person },
				by: { kind: "person", person: ana.principal.person },
			},
			context,
		);
		assert.deepEqual(await answerTo(ana, session, said), { id: 1, othersCanRead: true });
	});

	it("says what a review of the session's own folder is about", async () => {
		const ana = await pi.join("Ana");
		const session = await sessionOf(ana, false);
		const { url: _, ...local } = { ...said, host: "", repo: "", number: 0, title: "uncommitted changes" };
		assert.deepEqual(await answerTo(ana, session, local), { id: 1 });
		const entries = await transcript(ana, session);
		assert.ok(entries.includes("the changes in your working folder"), entries);
		assert.ok(!entries.includes("#0"), "no pull request is named");
	});

	it("is refused in a session the person can't send to", async () => {
		const [ana, bruno] = [await pi.join("Ana"), await pi.join("Bruno")];
		const session = await sessionOf(ana, false);
		const answer = await answerTo(bruno, session, { ...said, othersMayRead: true });
		assert.match(JSON.stringify(answer), /may not send messages/);
		assert.ok(!(await transcript(ana, session)).includes("acme/shop"));
		assert.deepEqual(await bruno.discussedIn(), []);
	});
});

describe("asking from a review's page", () => {
	const PULL = { host: "github.com", repo: "acme/shop", number: 7 };
	const TOOLS = "tools.gefersonhess__trail__tools__";
	const open = async (someone: Someone, target: ReviewTarget, tab = "one") => {
		const wire = new Wire<ToReviewPage>(pi.server, someone.principal, await someone.review(tab, target));
		await wire.opened;
		await wire.until(
			() => wire.messages.some(({ parts }) => parts?.about !== undefined),
			() => "the review",
		);
		return wire;
	};
	let calls = 0;
	const ask = async (wire: Wire<ToReviewPage>, params: object) => {
		const id = ++calls;
		wire.send({ call: { id, method: "question", params } });
		const answer = () => wire.messages.find(({ result }) => result?.id === id)?.result?.value;
		await wire.until(
			() => answer() !== undefined,
			() => "an answer",
		);
		const { id: _, ...rest } = answer() as Record<string, unknown>;
		return rest as { session?: SessionId; error?: string; othersCanRead?: boolean };
	};
	const editor = async (name: string) => {
		const someone = await pi.join(name);
		assert.ok(someone.principal.kind === "person");
		const by = { kind: "person", person: someone.principal.person } as const;
		await things.setRole({ workspace: things.pi, party: by, role: "editor", source: by, by }, context);
		return someone;
	};

	it("goes to the pull request's own chat, which the answer names", async () => {
		const ana = await editor("Ana");
		const wire = await open(ana, { pull: PULL });
		const quiet = await ask(wire, { ...said, text: "", folder: tmpdir() });
		const loud = await ask(wire, { ...said, folder: tmpdir(), ask: "q1" });
		assert.deepEqual(quiet, { session: loud.session });
		const entries = await transcript(ana, loud.session!);
		assert.ok(entries.includes('"ask":"q1"'), entries);
		assert.ok(entries.includes("keep them to a few sentences"), entries);
		wire.socket.close();
	});

	it("goes to the session whose folder it reviews, once the person knows who reads it", async () => {
		const ana = await editor("Ana");
		const machine = await pi.server.host.root(
			async (ctx) => until((await ctx.get(OneThing, { kind: ThisDevice.name })).thing, (id) => id !== "", ctx),
			context,
		);
		const session = await sessionOf(ana, true, { kind: "folder", location: { machine, folder: tmpdir() } });
		const wire = await open(ana, { session });
		assert.deepEqual(await ask(wire, said), { session, othersCanRead: true });
		assert.ok(!(await transcript(ana, session)).includes("acme/shop"));
		assert.deepEqual(await ask(wire, { ...said, othersMayRead: true }), { session });
		assert.ok((await transcript(ana, session)).includes("acme/shop#7"));
		wire.socket.close();
	});

	it("lets the chat's agent read the review, also right after its page closed", async () => {
		const ana = await editor("Ana");
		assert.ok(ana.principal.kind === "person");
		const code = `return (await ${TOOLS}read({})).text;`;
		const session = await sessionOf(ana, false, null, [callAnswer("codemode", { code }), "Done."]);
		await writeFile(
			join(pi.server.dataDir, "gefersonhess.trail.chats.json"),
			JSON.stringify({ [ana.principal.person]: { "github.com/acme/shop#7": session } }),
		);
		const wire = await open(ana, { pull: PULL });
		wire.socket.close();
		await wire.closed;
		const heard = await say(ana, session);
		assert.ok(heard.includes(`asked {"read":true,"othersCanRead":false}`), heard.slice(-1500));
	});
});

describe("a pull request's own chat", () => {
	let folder: string;
	beforeEach(async () => {
		folder = await realpath(await mkdtemp(join(tmpdir(), "trail-roam-checkout-")));
	});
	afterEach(() => rm(folder, { recursive: true, force: true }));

	const chatOf = async (someone: Someone, line: object): Promise<SessionId> => {
		const screen = await someone.open(crypto.randomUUID().slice(0, 8));
		await screen.shows("discuss false");
		screen.send({ input: JSON.stringify(line) });
		await screen.shows('"id"');
		const chat = screen.messages.find((message) => message.chat !== undefined)?.chat;
		assert.ok(chat, screen.text);
		return chat.session;
	};
	const maker = async (name: string) => {
		const someone = await pi.join(name);
		assert.ok(someone.principal.kind === "person");
		const { person } = someone.principal;
		await things.setRole(
			{
				workspace: things.pi,
				party: { kind: "person", person },
				role: "editor",
				source: { kind: "person", person },
				by: { kind: "person", person },
			},
			context,
		);
		return someone;
	};

	it("is private, works in the checkout, and stays the same one", async () => {
		const [ana, bruno] = [await maker("Ana"), await maker("Bruno")];
		const quiet = { ...said, text: "", folder };
		const [hers, his] = [await chatOf(ana, quiet), await chatOf(bruno, quiet)];
		assert.notEqual(hers, his);
		assert.equal(await chatOf(ana, quiet), hers);
		assert.notEqual(await chatOf(ana, { ...quiet, number: 8 }), hers);
		const beside = await ana.open("beside", hers);
		await beside.shows(`discuss true in ${folder} on #7`);
		assert.match(JSON.stringify(await answerTo(ana, his, said)), /may not send messages/);
	});

	it("hears what was said on the way there", async () => {
		const ana = await maker("Ana");
		const session = await chatOf(ana, { ...said, folder });
		const entries = await transcript(ana, session);
		assert.ok(entries.includes("Is this <right>?"), entries);
		assert.ok(entries.includes(`${folder} is a checkout of it`), entries);
	});

	it("is not for a person who may start no session", async () => {
		const ana = await pi.join("Ana");
		const screen = await ana.open("one");
		await screen.shows("discuss false");
		screen.send({ input: JSON.stringify({ ...said, folder }) });
		await screen.shows("may not start a session");
	});
});

describe("the folder of a session's agent", () => {
	let folder: string;
	beforeEach(async () => {
		folder = await realpath(await mkdtemp(join(tmpdir(), "trail-folder-")));
	});
	afterEach(() => rm(folder, { recursive: true }));

	it("goes to a person who may write to that agent, and to nobody else", async () => {
		const [ana, bruno] = [await pi.join("Ana"), await pi.join("Bruno")];
		const machine = await pi.server.host.root(
			async (ctx) => until((await ctx.get(OneThing, { kind: ThisDevice.name })).thing, (id) => id !== "", ctx),
			context,
		);
		assert.ok(ana.principal.kind === "person");
		const by = { kind: "person", person: ana.principal.person } as const;
		await things.setRole({ workspace: things.pi, party: by, role: "editor", source: by, by }, context);
		const session = await sessionOf(ana, true, { kind: "folder", location: { machine, folder } });
		await (await ana.open("one", session)).shows(`in ${folder}`);
		await (
			await bruno.open("two", await sessionOf(ana, false, { kind: "folder", location: { machine, folder } }))
		).shows("in undefined");
	});
});

describe("the agent's tools", () => {
	const SUGGESTED = { review: "acme/shop#7", comments: [{ path: "total.go", line: 3, text: "Round up?" }] };
	const TOOLS = "tools.gefersonhess__trail__tools__";
	/** A session whose agent runs `code` once a person says something, with Trail beside its chat. */
	const beside = async (someone: Someone, shared: boolean, code: string) => {
		const session = await sessionOf(someone, shared, null, [callAnswer("codemode", { code }), "Done."]);
		const screen = await someone.open("one", session);
		await screen.shows("discuss true");
		return { session, screen };
	};

	it("reach the review open beside the chat, and say whether others can read it", async () => {
		const ana = await pi.join("Ana");
		const code = `const read = await ${TOOLS}read({}); const diff = await ${TOOLS}diff({ path: "total.go" });
			const suggest = await ${TOOLS}suggest(${JSON.stringify(SUGGESTED)}); return [read.text, diff.text, suggest.text].join(" | ");`;
		for (const shared of [false, true]) {
			const { session } = await beside(ana, shared, code);
			const entries = await say(ana, session);
			assert.ok(entries.includes(`asked {"read":true,"othersCanRead":${shared}}`), entries);
			assert.ok(entries.includes(`asked {"diff":"total.go","othersCanRead":${shared}}`), entries);
			assert.ok(entries.includes(`asked {"suggest":${JSON.stringify(SUGGESTED)}}`), entries);
		}
	});

	it("reach the review from a pull request's chat shown beside it", async () => {
		const ana = await pi.join("Ana");
		assert.ok(ana.principal.kind === "person");
		const { person } = ana.principal;
		const code = `return (await ${TOOLS}read({})).text;`;
		const session = await sessionOf(ana, false, null, [callAnswer("codemode", { code }), "Done."]);
		await writeFile(
			join(pi.server.dataDir, "gefersonhess.trail.chats.json"),
			JSON.stringify({ [person]: { "github.com/acme/shop#7": session } }),
		);
		const screen = await ana.open("one");
		await screen.shows("discuss false");
		screen.send({ input: JSON.stringify({ ...said, text: "", folder: tmpdir() }) });
		await screen.shows('"id"');
		const { pi: _, ...chat } = screen.messages.find((message) => message.chat !== undefined)?.chat ?? {};
		assert.deepEqual(chat, { session, name: "acme/shop#7", write: true });
		assert.match(await say(ana, session), /asked {"read":true,"othersCanRead":false}/);
	});

	for (const [name, theirs, heard] of [
		["reach it again once the page is back with the chat", true, /asked {"read":true/],
		["never reach a review of somebody whose chat it isn't", false, /nobody has Trail open/],
	] as const) {
		it(name, async () => {
			const [ana, bruno] = [await pi.join("Ana"), await pi.join("Bruno")];
			assert.ok(ana.principal.kind === "person");
			const code = `return (await ${TOOLS}read({})).text;`;
			const session = await sessionOf(ana, false, null, [callAnswer("codemode", { code }), "Done."]);
			await writeFile(
				join(pi.server.dataDir, "gefersonhess.trail.chats.json"),
				JSON.stringify({ [ana.principal.person]: { "github.com/acme/shop#7": session } }),
			);
			await (await (theirs ? ana : bruno).open("one", undefined, session)).shows("discuss false");
			assert.match(await say(ana, session), heard);
		});
	}

	it("say why there is nothing to read", async () => {
		const ana = await pi.join("Ana");
		const gone = await beside(ana, false, `return await ${TOOLS}diff({ path: "gone.go" });`);
		assert.match(await say(ana, gone.session), /no such file/);
		const closed = await beside(ana, false, `return await ${TOOLS}read({});`);
		closed.screen.socket.close();
		await closed.screen.closed;
		assert.match(await say(ana, closed.session), /nobody has Trail open beside this chat/);
	});
});
