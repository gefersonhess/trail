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

/** Says the params of a page's call as its `discuss` line, answers the call with what came of it, and an ask with itself. */
const TRAIL = `#!${process.execPath}
const { createInterface } = require("node:readline");
const say = (line) => console.log(JSON.stringify(line));
createInterface({ input: process.stdin }).on("line", (text) => {
	const { screen, discussed, ask, review, call } = JSON.parse(text);
	if (review !== undefined) say({ screen, parts: { about: { status: "ready", title: review.folder } } });
	if (call !== undefined) say({ screen, discuss: { ...call.params, id: call.id } });
	if (discussed !== undefined) say({ screen, result: { id: discussed.id, value: discussed } });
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
let folder: string;
let wires: Wire<ToReviewPage>[];
beforeEach(async () => {
	wires = [];
	folder = await realpath(await mkdtemp(join(tmpdir(), "trail-folder-")));
	await fake("trail", TRAIL);
	pi = await piWithTrail({ plugins: [TEST_MODEL_PROVIDER] });
	things = await thingsStore(pi.server.host, context);
});
afterEach(async () => {
	process.env.PATH = PATH;
	for (const { socket } of wires) socket.close();
	await pi.close();
	await rm(folder, { recursive: true, force: true });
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

const PULL = { host: "github.com", repo: "acme/shop", number: 7 };
const TOOLS = "tools.gefersonhess__trail__tools__";

const open = async (someone: Someone, target: ReviewTarget, tab = "one") => {
	const wire = new Wire<ToReviewPage>(pi.server, someone.principal, await someone.review(tab, target));
	wires.push(wire);
	await wire.opened;
	await wire.until(
		() => wire.messages.some(({ parts, end }) => parts?.about !== undefined || end === true),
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

/** Where a session's agent works in `folder` on this machine. */
const inFolder = async (folder: string) => {
	const machine = await pi.server.host.root(
		async (ctx) => until((await ctx.get(OneThing, { kind: ThisDevice.name })).thing, (id) => id !== "", ctx),
		context,
	);
	return { kind: "folder", location: { machine, folder } };
};

/** Makes `session` the chat `someone` has for the pull request. */
const keepChat = async ({ principal }: Someone, session: SessionId) => {
	assert.ok(principal.kind === "person");
	await writeFile(
		join(pi.server.dataDir, "gefersonhess.trail.chats.json"),
		JSON.stringify({ [principal.person]: { "github.com/acme/shop#7": session } }),
	);
};

/** What came of saying `line` from the review of what `session`'s agent changed. */
const answerTo = async (someone: Someone, session: SessionId, line: object) =>
	ask(await open(someone, { session }, crypto.randomUUID()), line);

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
	it("puts the person's message in front of the session's agent", async () => {
		const ana = await editor("Ana");
		const session = await sessionOf(ana, false, await inFolder(folder));
		assert.deepEqual(await answerTo(ana, session, said), { session });
		const entries = await transcript(ana, session);
		for (const shown of ["gefersonhess.trail.discussed", "acme/shop#7", "Is this <right>?", '"name":"Ana"']) {
			assert.ok(entries.includes(shown), `${shown} in ${entries}`);
		}
		assert.ok(entries.includes("a &lt; b &amp;&amp; c"), "the code can't end its own tag");
		assert.deepEqual(await ana.discussedIn(), [session]);
	});

	it("asks before others can read the code", async () => {
		const ana = await editor("Ana");
		const session = await sessionOf(ana, true, await inFolder(folder));
		assert.deepEqual(await answerTo(ana, session, said), { session, othersCanRead: true });
		assert.ok(!(await transcript(ana, session)).includes("acme/shop"));
		assert.deepEqual(await ana.discussedIn(), []);

		assert.deepEqual(await answerTo(ana, session, { ...said, othersMayRead: true }), { session });
		assert.ok((await transcript(ana, session)).includes("acme/shop#7"));
	});

	it("asks before a person let into a private session can read the code", async () => {
		const [ana, bruno] = [await editor("Ana"), await pi.join("Bruno")];
		assert.ok(ana.principal.kind === "person" && bruno.principal.kind === "person");
		const session = await sessionOf(ana, false, await inFolder(folder));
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
		assert.deepEqual(await answerTo(ana, session, said), { session, othersCanRead: true });
	});

	it("says what a review of the session's own folder is about", async () => {
		const ana = await editor("Ana");
		const session = await sessionOf(ana, false, await inFolder(folder));
		const { url: _, ...local } = { ...said, host: "", repo: "", number: 0, title: "uncommitted changes" };
		assert.deepEqual(await answerTo(ana, session, local), { session });
		const entries = await transcript(ana, session);
		assert.ok(entries.includes("the changes in your working folder"), entries);
		assert.ok(!entries.includes("#0"), "no pull request is named");
	});
});

describe("asking from a review's page", () => {
	it("goes to the pull request's own chat, which the answer names", async () => {
		const ana = await editor("Ana");
		const wire = await open(ana, { pull: PULL });
		const quiet = await ask(wire, { ...said, text: "", folder });
		const loud = await ask(wire, { ...said, folder, ask: "q1" });
		assert.deepEqual(quiet, { session: loud.session });
		const entries = await transcript(ana, loud.session!);
		assert.ok(entries.includes('"ask":"q1"'), entries);
		assert.ok(entries.includes("keep them to a few sentences"), entries);
	});

	it("lets the chat's agent read the review, also right after its page closed", async () => {
		const ana = await editor("Ana");
		const code = `return (await ${TOOLS}read({})).text;`;
		const session = await sessionOf(ana, false, null, [callAnswer("codemode", { code }), "Done."]);
		await keepChat(ana, session);
		const wire = await open(ana, { pull: PULL });
		wire.socket.close();
		await wire.closed;
		const heard = await say(ana, session);
		assert.ok(heard.includes(`asked {"read":true,"othersCanRead":false}`), heard.slice(-1500));
	});
});

describe("a pull request's own chat", () => {
	const chatOf = async (someone: Someone, line: object, number = PULL.number): Promise<SessionId> => {
		const wire = await open(someone, { pull: { ...PULL, number } });
		const { session, error } = await ask(wire, { ...line, number, folder });
		assert.ok(session, error);
		return session;
	};
	const quiet = { ...said, text: "" };

	it("is private, works in the checkout, and stays the same one", async () => {
		const [ana, bruno] = [await editor("Ana"), await editor("Bruno")];
		const [hers, his] = [await chatOf(ana, quiet), await chatOf(bruno, quiet)];
		assert.notEqual(hers, his);
		assert.equal(await chatOf(ana, quiet), hers);
		assert.notEqual(await chatOf(ana, quiet, 8), hers);
		const beside = await open(ana, { session: hers });
		assert.equal(beside.messages[0]?.parts?.about?.title, folder);
	});

	it("is known by its session to its person, and to nobody else", async () => {
		const [ana, bruno] = [await editor("Ana"), await editor("Bruno")];
		const session = await chatOf(ana, quiet);
		assert.deepEqual(await ana.pullOf(session), PULL);
		assert.equal(await bruno.pullOf(session), null);
	});

	it("hears what was said on the way there", async () => {
		const ana = await editor("Ana");
		const entries = await transcript(ana, await chatOf(ana, said));
		assert.ok(entries.includes("Is this <right>?"), entries);
		assert.ok(entries.includes(`${folder} is a checkout of it`), entries);
	});

	it("is not for a person who may start no session", async () => {
		const wire = await open(await pi.join("Ana"), { pull: PULL });
		assert.match((await ask(wire, { ...said, folder })).error ?? "", /may not start a session/);
	});
});

describe("the agent's tools", () => {
	const SUGGESTED = { review: "acme/shop#7", comments: [{ path: "total.go", line: 3, text: "Round up?" }] };
	/** A session whose agent runs `code` once a person says something, with the review of its folder open. */
	const beside = async (someone: Someone, shared: boolean, code: string) => {
		const script = [callAnswer("codemode", { code }), "Done."];
		const session = await sessionOf(someone, shared, await inFolder(folder), script);
		await open(someone, { session });
		return session;
	};

	it("reach the review of the chat, and say whether others can read it", async () => {
		const ana = await editor("Ana");
		const code = `const read = await ${TOOLS}read({}); const diff = await ${TOOLS}diff({ path: "total.go" });
			const suggest = await ${TOOLS}suggest(${JSON.stringify(SUGGESTED)}); return [read.text, diff.text, suggest.text].join(" | ");`;
		for (const shared of [false, true]) {
			const session = await beside(ana, shared, code);
			const entries = await say(ana, session);
			assert.ok(entries.includes(`asked {"read":true,"othersCanRead":${shared}}`), entries);
			assert.ok(entries.includes(`asked {"diff":"total.go","othersCanRead":${shared}}`), entries);
			assert.ok(entries.includes(`asked {"suggest":${JSON.stringify(SUGGESTED)}}`), entries);
		}
	});

	it("say why there is nothing to read", async () => {
		const ana = await editor("Ana");
		const gone = await beside(ana, false, `return await ${TOOLS}diff({ path: "gone.go" });`);
		assert.match(await say(ana, gone), /no such file/);
	});

	it("never reach a review of somebody whose chat it isn't", async () => {
		const [ana, bruno] = [await editor("Ana"), await editor("Bruno")];
		const code = `return (await ${TOOLS}read({})).text;`;
		const session = await sessionOf(ana, false, null, [callAnswer("codemode", { code }), "Done."]);
		await keepChat(ana, session);
		await open(bruno, { pull: PULL });
		assert.match(await say(ana, session), /nobody has the review of this chat open/);
	});
});
