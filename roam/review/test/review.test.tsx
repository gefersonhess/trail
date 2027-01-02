import assert from "node:assert/strict";
import { afterEach, beforeEach, it } from "node:test";
import { BACKGROUND_CONTEXT as context } from "@earendil-works/pi-roam/v1";
import { ids } from "@earendil-works/pi-roam/v1/testing";
import { type PageStandIns, pageStandIns } from "@earendil-works/pi-roam/v1/testing/page";
import type { FromReviewPage, ReviewCall, Settings, ToReviewPage } from "../../trail/review-messages.ts";
import { ReviewClient } from "../client.ts";
import { Review } from "../review.tsx";
import reviewWeb from "../web.tsx";
import { shop } from "./shop.ts";

/** trail's end of the page's socket, with a real review behind it. */
class Trail extends EventTarget {
	static readonly OPEN = 1;
	static last: Trail | undefined;
	static answers: Readonly<Record<string, object>> = {};
	static parts: NonNullable<ToReviewPage["parts"]>;
	readyState = 0;
	readonly calls: ReviewCall[] = [];
	onopen?: () => void;
	onmessage?: (event: { data: string }) => void;
	onclose?: (event: { code: number }) => void;

	constructor() {
		super();
		Trail.last = this;
		setTimeout(() => {
			this.readyState = 1;
			this.onopen?.();
			this.says({ parts: Trail.parts });
		});
	}
	send(text: string): void {
		const { call } = JSON.parse(text) as FromReviewPage;
		this.calls.push(call);
		const file = shop.files[(call.params as { path?: string }).path ?? ""];
		const value = {
			lines: file?.lines,
			names: file?.names,
			hover: { text: "" },
			send: { url: "https://ghe.test/review", sent: 1 },
			...Trail.answers,
		}[call.method];
		setTimeout(() => this.says({ result: { id: call.id, value: value ?? {} } } as ToReviewPage));
	}
	close(): void {
		this.readyState = 3;
	}
	says(message: ToReviewPage): void {
		this.onmessage?.({ data: JSON.stringify(message) });
	}
}

const settings: Settings = {
	layout: "unified",
	tint: false,
	seenOnScroll: true,
	instructions: "",
	files: [],
	titles: [],
	labels: [],
	authors: [],
};
const RealSocket = globalThis.WebSocket;
let page: PageStandIns;
let client: ReviewClient;
let again: number;

const open = async (parts: Partial<typeof Trail.parts> = {}) => {
	Trail.parts = { about: shop.about, outline: shop.outline, marks: { seen: [] }, settings, ...parts };
	Trail.answers = {};
	again = 0;
	client = new ReviewClient(
		async () => ({ url: "/x/gefersonhess.trail/review/one/two" }),
		async (run) => ({ kind: "done", value: await run(context) }),
	);
	page.render(<Review client={client} onAgain={() => again++} />);
	client.start();
};
beforeEach(async () => {
	globalThis.WebSocket = window.WebSocket = Trail as unknown as typeof WebSocket;
	localStorage.clear();
	page = await pageStandIns(
		{
			tree: { workspace: ids.workspace("pi"), kind: ids.kind("pi.things.pi"), name: "Root" },
			serve: [],
			facets: [{ name: "gefersonhess.review", facet: reviewWeb }],
		},
		context,
	);
});
afterEach(async () => {
	client.stop();
	await page.close(context);
	globalThis.WebSocket = window.WebSocket = RealSocket;
});

const started = async () => {
	await page.screen.findByRole("button", { name: /Start with the first change/ });
	(document.querySelector("[tabindex='0']") as HTMLElement).focus();
};
/** Types as a person does: `]s` is two keys. */
const press = async (keys: string) =>
	page.user.keyboard(keys.replaceAll("[", "[[").replaceAll("<", "{").replaceAll(">", "}"));
const code = () => page.screen.findByRole("region", { name: "Code" });
const cursorLine = async () => (await code()).querySelector("[data-cursor]")?.textContent ?? "";
const current = () => document.querySelector("nav [aria-current]")?.textContent ?? "";

it("goes through the change in the order of its numbers, and back to the exact line", async () => {
	await open();
	await started();
	await press("]s");
	assert.match(await cursorLine(), /func placeOrder/);
	assert.match(current(), /^1.*placeOrder/);
	await press("]]");
	assert.match(await cursorLine(), /charge\(ctx/);
	await press("]]");
	assert.match(await cursorLine(), /func charge/);
	page.screen.getByText("main › handleOrder › placeOrder ›", { exact: false });
	await page.user.keyboard("{Control>}o{/Control}");
	assert.match(await cursorLine(), /if err := charge\(ctx/);
});

it("says so when the next change is on another branch", async () => {
	await open();
	await started();
	await press("4]s");
	assert.match(await cursorLine(), /func refund/);
	page.screen.getByText(/handleRefund calls refund/);
	page.screen.getByText("you were here");
});

it("marks as seen what was on screen for a moment, and nothing else", async () => {
	await open();
	await started();
	await press("]s");
	await page.screen.findAllByText(/^1 of \d+ seen$/);
	const told = Trail.last!.calls.filter(({ method }) => method === "seen").map(({ params }) => params);
	const placeOrder = shop.outline.stops[0]!;
	assert.deepEqual(told, [{ hunks: shop.outline.nodes[placeOrder.node!]!.hunks, seen: true }]);
});

it("follows what the person set for every review", async () => {
	await open({ settings: { ...settings, layout: "side-by-side", tint: true, seenOnScroll: false } });
	await started();
	await press("]s");
	const shown = await code();
	assert.notEqual(shown.querySelector("[data-side='base']"), null);
	assert.notEqual(shown.closest("[data-tint]"), null);
	await new Promise((resolve) => setTimeout(resolve, 600));
	assert.deepEqual(calls("seen"), []);
	await press("t");
	assert.deepEqual(calls("settings")[0]?.params, { layout: "unified" });
	assert.equal(shown.querySelector("[data-side='base']"), null);
});

it("moves through the call tree with the same keys, and opens what was picked", async () => {
	await open();
	await started();
	await press("]s");
	await code();
	await page.user.keyboard("{Tab}");
	await press("j");
	await page.user.keyboard("{Enter}");
	assert.match(await cursorLine(), /func charge/);
	await page.user.click(page.screen.getByRole("button", { name: /CHANGELOG\.md/ }));
	assert.match(current(), /CHANGELOG/);
});

it("shows both versions side by side, and steps from one to the other", async () => {
	await open();
	await started();
	await press("2]st");
	const shown = await code();
	assert.notEqual(shown.querySelector("[data-side='base']"), null);
	await press("0h");
	assert.notEqual(shown.querySelector("[data-side='base'] [data-as~='cursor']"), null);
	await press("$l");
	assert.notEqual(shown.querySelector("[data-side='head'] [data-as~='cursor']"), null);
});

it("opens where the person left it", async () => {
	const stop = shop.outline.stops[1]!;
	const [line] = shop.outline.nodes[stop.node!]!.lines;
	await open({ marks: { seen: [], place: { node: stop.node!, file: stop.file, side: "head", line: line + 2 } } });
	assert.match(await cursorLine(), /for try := range 3|err := gateway/);
});

it("stays where the person is when the change is renewed", async () => {
	await open();
	await started();
	await press("2]sj");
	const before = await cursorLine();
	Trail.last!.says({ parts: { outline: { ...shop.outline } } });
	await new Promise((resolve) => setTimeout(resolve, 50));
	assert.equal(await cursorLine(), before);
});

it("says why a review can't be opened, and tries again", async () => {
	await open();
	Trail.parts = { about: { ...shop.about, status: "failed", error: "GitHub says no." } };
	await page.screen.findByText("GitHub says no.", { exact: false });
	await page.user.click(page.screen.getByRole("button", { name: "Try again" }));
	assert.equal(again, 1);
});

it("lists every key", async () => {
	await open();
	await started();
	await press("?");
	await page.screen.findByRole("region", { name: "Keys" });
	await page.user.keyboard("{Escape}");
	assert.equal(page.screen.queryByRole("region", { name: "Keys" }), null);
});

const pathAt = () => {
	const tree = page.screen.queryByRole("navigation", { name: "Call tree" });
	if (tree === null) return "hidden";
	if (tree.closest("main") !== null) throw new Error("the path is inside the code");
	if (tree.parentElement?.querySelector("main") === null) return "left";
	const main = document.querySelector("main")!;
	return (tree.compareDocumentPosition(main) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0 ? "above" : "below";
};

it("puts the path where they ask, and remembers it for each layout", async () => {
	await open();
	await started();
	await press("]s");
	assert.equal(pathAt(), "left");
	await press("|j");
	assert.equal(pathAt(), "below");
	await press("t");
	assert.equal(pathAt(), "above");
	await page.user.keyboard("\\");
	assert.equal(pathAt(), "hidden");
	await press("t");
	assert.equal(pathAt(), "below");
	await press("t");
	assert.equal(pathAt(), "hidden");
	await page.user.keyboard("\\");
	assert.equal(pathAt(), "above");
});

it("lists the places of the path while it waits for the key", async () => {
	await open();
	await started();
	await page.user.click(page.screen.getByRole("button", { name: /^Path: left/ }));
	await page.user.click(page.screen.getByRole("menuitemradio", { name: /On top/ }));
	assert.equal(page.screen.queryByRole("menu"), null);
	assert.equal(pathAt(), "above");
	await press("|");
	page.screen.getByRole("menu");
	await page.user.keyboard("{Escape}");
	assert.equal(page.screen.queryByRole("menu"), null);
});

const inWindow = () => page.screen.queryByRole("region", { name: "Window" });
const windowLine = () => inWindow()?.querySelector("[data-cursor]")?.textContent ?? "";

it("shows the next change in a window, and leaves the review where it is", async () => {
	await open();
	await started();
	await press("]s");
	const before = await cursorLine();
	await press(">s");
	assert.match(windowLine(), /func charge/);
	assert.equal(await cursorLine(), before);
	await press("]s");
	assert.match(windowLine(), /func backoff/);
	await page.user.keyboard("{Control>}o{/Control}");
	assert.match(windowLine(), /func charge/);
	await page.user.keyboard("{Control>}o{/Control}");
	assert.equal(inWindow(), null);
	assert.equal(await cursorLine(), before);
});

it("opens what the window shows as the main view, and can go back", async () => {
	await open();
	await started();
	await press("]s");
	await press(">s");
	await page.user.keyboard("{Enter}");
	assert.equal(inWindow(), null);
	assert.match(await cursorLine(), /func charge/);
	await page.user.keyboard("{Control>}o{/Control}");
	assert.match(await cursorLine(), /func placeOrder/);
});

it("doesn't count what only the window showed as seen", async () => {
	await open({ marks: { seen: shop.outline.nodes[shop.outline.stops[0]!.node!]!.hunks } });
	await started();
	await press("]s");
	await press(">s");
	await new Promise((resolve) => setTimeout(resolve, 600));
	assert.deepEqual(
		Trail.last!.calls.filter(({ method }) => method === "seen"),
		[],
	);
	await press("q");
	assert.equal(inWindow(), null);
});

const about = { ...shop.about, pull: { host: "ghe.test", repo: "acme/shop", number: 12 } };
const comment = (id: number, author: string, body: string) => ({
	id,
	url: "",
	author,
	body,
	at: "2027-01-01T10:00:00Z",
});
const threads = {
	viewer: "ana",
	threads: [
		{ id: "asked", path: "payments.go", line: 47, comments: [comment(1, "ana", "Was the save missing before?")] },
		{
			id: "answered",
			path: "payments.go",
			line: 30,
			comments: [comment(2, "ana", "Why three times?"), comment(3, "marta", "The gateway drops 1 call in 200.")],
		},
		{ id: "done", path: "payments.go", line: 18, resolved: true, comments: [comment(4, "marta", "Done.")] },
	],
};
const draft = { path: "payments.go", side: "head", line: 31, kind: "blocking", body: "Can renewals skip it?" } as const;
const drafts = {
	drafts: [{ ...draft, id: "d1" }],
	verdict: "comment",
	body: "",
	sending: false,
	reviewed: false,
} as const;
const calls = (...methods: string[]) =>
	Trail.last!.calls.filter(({ method }) => methods.includes(method)).map(({ method, params }) => ({ method, params }));
const eventually = async (check: () => void) => {
	for (let tries = 0; ; tries++) {
		try {
			return check();
		} catch (error) {
			if (tries > 100) throw error;
			await new Promise((done) => setTimeout(done, 10));
		}
	}
};
const ctrl = (key: string) => page.user.keyboard(`{Control>}${key}{/Control}`);

it("looks up the name at the cursor, and closes what it says", async () => {
	await open();
	await started();
	await press("]s]]wK");
	Trail.answers = { hover: { text: "func charge(ctx context.Context) error" } };
	await press("{Escape}");
	await press("K");
	const said = () => page.screen.queryByRole("region", { name: /^What \w+ is$/ })?.textContent ?? "";
	await eventually(() => assert.match(said(), /func charge\(ctx context.Context\) error/));
	const asked = calls("hover").at(-1)!.params as { path: string; line: number; at: number };
	const line = shop.files[asked.path]!.lines.lines.find(({ n }) => n === asked.line)!;
	assert.match(line.t.slice(asked.at), /^\w+/, "the cursor is on a name");
	await press("{Escape}");
	assert.equal(said(), "");
	assert.match(await cursorLine(), /charge\(ctx/);
});

it("goes to where a name is declared, and back to the line", async () => {
	await open();
	await started();
	await press("]s]]");
	const charge = Object.values(shop.outline.nodes).find(({ short }) => short === "charge")!;
	Trail.answers = {
		definition: { places: [{ path: charge.file, side: "head", line: charge.lines[0], at: 5 }] },
	};
	await press("gd");
	await eventually(() => assert.match(document.querySelector("[data-cursor]")!.textContent, /func charge/));
	assert.match(current(), /charge/);
	await page.user.keyboard("{Control>}o{/Control}");
	assert.match(await cursorLine(), /if err := charge\(ctx/);
});

it("shows a library's declaration in the window, with the code of its file", async () => {
	await open();
	await started();
	await press("]s]]");
	const text = ["package errors", "", "func New(text string) error {"];
	Trail.answers = {
		definition: { places: [{ path: "errors/errors.go", side: "head", line: 3, at: 5, library: true, text }] },
	};
	await press("gD");
	const shown = await page.screen.findByRole("region", { name: "Window" });
	assert.match(shown.textContent, /library errors\/errors.go/);
	assert.match(shown.textContent, /func New\(text string\) error/);
	assert.match(await cursorLine(), /charge\(ctx/, "the review stays where it is");
	await press("{Enter}cc");
	await page.screen.findByText(/only for reading/);
});

it("keeps a comment on the line for the review, and gives the keys back", async () => {
	await open({ about });
	await started();
	await press("]scc");
	await page.user.keyboard("Who releases it?");
	await ctrl("s");
	await eventually(() => assert.equal(page.screen.queryByRole("textbox"), null));
	assert.deepEqual(calls("draft"), [
		{
			method: "draft",
			params: { path: "payments.go", side: "head", line: 16, kind: "blocking", body: "Who releases it?" },
		},
	]);
	await press("j");
	assert.match(await cursorLine(), /^17/);
});

it("starts a thread at once on the selected lines, with a suggestion for them", async () => {
	await open({ about });
	await started();
	await press("]sVjcn");
	await ctrl("g");
	await ctrl("y");
	await eventually(() => assert.equal(calls("post").length, 1));
	assert.deepEqual(calls("post")[0]!.params, {
		path: "payments.go",
		side: "head",
		line: 16,
		endLine: 17,
		kind: "nit",
		body: "```suggestion\nfunc placeOrder(ctx context.Context, o Order) error {\n\tif err := charge(ctx, o); err != nil {\n```",
	});
});

it("keeps what was typed when the box closes", async () => {
	await open({ about });
	await started();
	await press("]scq");
	await page.user.keyboard("Half a thought");
	await press("{Escape}q");
	assert.equal(page.screen.queryByRole("textbox"), null);
	await press("cq");
	assert.equal(((await page.screen.findByRole("textbox")) as HTMLTextAreaElement).value, "Half a thought");
});

it("shows a thread at the end of its line, and answers it there", async () => {
	await open({ about, threads });
	await started();
	await press("]s]s30G");
	page.screen.getByRole("button", { name: "● you, 1 reply" });
	await press("{Enter}");
	await eventually(() => assert.match(document.body.textContent, /The gateway drops 1 call in 200/));
	await press("r");
	await page.user.keyboard("Thanks.");
	await ctrl("y");
	await eventually(() =>
		assert.deepEqual(calls("post"), [
			{ method: "post", params: { thread: "answered", kind: "note", body: "Thanks." } },
		]),
	);
});

it("goes from one open thread or comment to the next, and around", async () => {
	await open({ about, threads, drafts });
	await started();
	for (const line of [/^30/, /^31/, /^47/, /^30/]) {
		await press("]t");
		assert.match(await cursorLine(), line);
	}
	await press("[t");
	assert.match(await cursorLine(), /^47/);
});

it("lists the threads by who waits for whom, and shows one in the code", async () => {
	await open({ about, threads });
	await started();
	await press("T");
	const list = page.screen.getByRole("navigation", { name: "Threads" });
	assert.deepEqual(
		[...list.querySelectorAll("h3")].map(({ textContent }) => textContent),
		["waiting on you 1", "waiting on them 1", "resolved 1"],
	);
	assert.match(list.querySelector("[aria-current]")?.textContent ?? "", /charge · 30/);
	await press("fff");
	assert.equal(list.querySelectorAll("h3").length, 1);
	await press("f");
	await press("x");
	assert.deepEqual(calls("resolve")[0]?.params, { thread: "answered", resolved: true });
	await press("j{Enter}");
	assert.match(await cursorLine(), /^47/);
	assert.match(current(), /refund/);
});

it("sends the review from the end of the comments", async () => {
	await open({ about, threads, drafts });
	await started();
	await page.user.click(page.screen.getByRole("button", { name: "Send review · 1" }));
	assert.equal(
		(page.screen.getByRole("textbox", { name: "your comment" }) as HTMLTextAreaElement).value,
		"Can renewals skip it?",
	);
	await page.user.type(page.screen.getByRole("textbox", { name: "summary" }), "One thing.");
	await page.user.click(page.screen.getByRole("button", { name: "Request changes" }));
	const link = await page.screen.findByRole("link", { name: "See it on GitHub" });
	assert.equal(link.getAttribute("href"), "https://ghe.test/review");
	assert.deepEqual(calls("summary", "send"), [
		{ method: "summary", params: { verdict: "request-changes", body: "One thing." } },
		{ method: "send", params: {} },
	]);
});

it("edits, leaves out and drops a comment", async () => {
	await open({ about, drafts });
	await started();
	await press("S");
	await page.user.click(page.screen.getByRole("button", { name: "Leave out" }));
	assert.deepEqual(calls("draft")[0]?.params, {
		id: "d1",
		kind: "blocking",
		body: "Can renewals skip it?",
		leftOut: true,
	});
	await press("ceA Please.");
	await ctrl("s");
	await eventually(() => assert.equal(calls("draft").length, 2));
	assert.equal((calls("draft")[1]!.params as { body: string }).body, "Can renewals skip it? Please.");
	await press("cd");
	assert.deepEqual(calls("undraft")[0]?.params, { ids: ["d1"] });
});

const ai = { findings: [], asked: [] };
const onLine31 = { path: "payments.go", side: "head", line: 31 } as const;

it("asks the agent about a line, and shows what it answers there", async () => {
	await open({ about, drafts, ai });
	await started();
	await press("]t");
	await press("ca");
	await page.user.keyboard("Is it safe?");
	await ctrl("e");
	await eventually(() =>
		assert.deepEqual(calls("question"), [{ method: "question", params: { ...onLine31, text: "Is it safe?" } }]),
	);
	assert.deepEqual(calls("draft"), []);
	const asked = { ...onLine31, id: "q1", question: "Is it safe?" };
	Trail.last!.says({ parts: { ai: { ...ai, asked: [asked] } } });
	await page.screen.findByText(/The agent is on it/);
	Trail.last!.says({ parts: { ai: { ...ai, asked: [{ ...asked, answer: "Only on weekdays." }] } } });
	await eventually(() => assert.match(document.body.textContent ?? "", /Only on weekdays/));
	page.screen.getByText("you asked about line 31", { exact: false });
	await page.user.click(page.screen.getByRole("button", { name: "Make it a comment" }));
	assert.equal(page.screen.getByRole<HTMLTextAreaElement>("textbox").value, "Only on weekdays.");
	await ctrl("s");
	await eventually(() =>
		assert.deepEqual(calls("draft")[0]?.params, { ...onLine31, kind: "blocking", body: "Only on weekdays." }),
	);
});

it("asks the person before the code goes where others read it", async () => {
	await open({ about, ai });
	Trail.answers = { question: { othersCanRead: true } };
	await started();
	await press("]sca");
	await page.user.keyboard("Why?");
	await ctrl("e");
	await page.user.click(await page.screen.findByRole("button", { name: "Send it" }));
	await eventually(() =>
		assert.deepEqual(
			calls("question").map(({ params }) => (params as { othersMayRead?: boolean }).othersMayRead),
			[undefined, true],
		),
	);
});

it("keeps, edits and discards what the agent suggests", async () => {
	const finding = { id: "f1", path: "payments.go", line: 31, kind: "nit", text: "Name the limit." } as const;
	await open({ about, drafts, ai: { ...ai, overview: "It charges.", findings: [finding] } });
	await started();
	await press("A");
	await page.user.click(page.screen.getByRole("button", { name: /Name the limit/ }));
	await page.user.click(page.screen.getByRole("button", { name: "Keep" }));
	assert.deepEqual(calls("draft")[0]?.params, { ...onLine31, finding: "f1", kind: "nit", body: "Name the limit." });
	await press("cd");
	assert.deepEqual(calls("finding")[0]?.params, { id: "f1", state: "dismissed" });
	await press("ce");
	await page.user.keyboard("A Please.");
	await ctrl("s");
	await eventually(() =>
		assert.deepEqual(calls("draft")[1]?.params, {
			...onLine31,
			finding: "f1",
			kind: "nit",
			body: "Name the limit. Please.",
		}),
	);
});

it("has the agent review the change only when asked, with the person's instructions", async () => {
	await open({ about, ai: { ...ai, blocked: "the code on ghe.test doesn't go to an agent", canAllow: true } });
	await started();
	await press("A");
	assert.equal(page.screen.getByRole<HTMLButtonElement>("button", { name: "Ask for a review" }).disabled, true);
	await page.user.click(page.screen.getByRole("button", { name: "Allow it" }));
	assert.equal(calls("allow").length, 1);
	Trail.last!.says({ parts: { ai } });
	await eventually(() =>
		assert.equal(page.screen.getByRole<HTMLButtonElement>("button", { name: "Ask for a review" }).disabled, false),
	);
	assert.deepEqual(calls("question"), []);
	await page.user.click(page.screen.getByRole("textbox", { name: "Your instructions, for every review" }));
	await page.user.keyboard("Mind the locks.");
	await page.user.click(page.screen.getByRole("button", { name: "Ask for a review" }));
	await eventually(() =>
		assert.deepEqual(calls("settings", "question"), [
			{ method: "settings", params: { instructions: "Mind the locks." } },
			{ method: "question", params: { kind: "review" } },
		]),
	);
});

it("has the agent draw the path they are on, in the chat", async () => {
	await open({ about, ai });
	await started();
	await press("gp");
	await page.screen.findByText("Be on a path for the agent to draw it.");
	await press("]sgp");
	await eventually(() => assert.deepEqual(calls("question")[0]?.params, { kind: "draw", route: "p1" }));
	await page.screen.findByRole("button", { name: /Close the chat/ });
});

it("says what happened since a visit long ago, without the agent", async () => {
	const missed = { since: "2026-12-01T10:00:00Z", commits: ["Retry the charge"], comments: ["marta: Done."] };
	await open({ about, ai: { ...ai, missed } });
	await started();
	page.screen.getByText("Retry the charge");
	page.screen.getByText("1 new comment");
	assert.deepEqual(calls("question"), []);
	await page.user.click(page.screen.getByRole("button", { name: /catch-up note/ }));
	assert.deepEqual(calls("question")[0]?.params, { kind: "note" });
});

it("starts a reply from what the agent said of a thread, and has it fix the person's own pull request", async () => {
	const asked = [{ id: "q1", thread: "answered", question: "Is that so?", answer: "It is, see the log." }];
	await open({ about: { ...about, pull: { ...about.pull, author: "ana" } }, threads, ai: { ...ai, asked } });
	await started();
	await press("T");
	await page.user.click(page.screen.getByRole("button", { name: "Write a reply from this" }));
	assert.equal(
		page.screen.getByRole<HTMLTextAreaElement>("textbox", { name: "your reply" }).value.trim(),
		"It is, see the log.",
	);
	await page.user.click(page.screen.getByRole("button", { name: /Fix this/ }));
	assert.deepEqual(calls("question")[0]?.params, { kind: "fix", thread: "answered" });
});

const commits = (run?: { first: string; last: string }) => ({
	commits: ["first", "second", "third"].map((subject, i) => ({
		id: `c${i}`,
		short: `c${i}`,
		subject,
		author: "ana",
		date: "2026-12-20T10:00:00Z",
	})),
	since: 2,
	...(run === undefined ? {} : { run }),
});

it("reviews a run of the commits, and then the whole change again", async () => {
	await open({ commits: commits() });
	await started();
	await press("C");
	await page.screen.findByText("since your review");
	await press("jVj{Enter}");
	await eventually(() =>
		assert.deepEqual(calls("commits"), [{ method: "commits", params: { first: "c1", last: "c2" } }]),
	);
	Trail.last!.says({ parts: { commits: commits({ first: "c1", last: "c2" }) } });
	await page.screen.findByRole("button", { name: /2 of 3 commits/ });
	await started();
	await press("a");
	await eventually(() => assert.deepEqual(calls("commits").at(-1)?.params, {}));
});

it("goes to only what came since the last review with gs, and says when there is nothing", async () => {
	await open({ commits: commits() });
	await started();
	await press("gs");
	await eventually(() =>
		assert.deepEqual(calls("commits"), [{ method: "commits", params: { first: "c1", last: "c2" } }]),
	);
	Trail.last!.says({ parts: { commits: commits({ first: "c1", last: "c2" }) } });
	await page.screen.findByRole("button", { name: /2 of 3 commits/ });
	await started();
	await press("gs");
	await eventually(() => assert.deepEqual(calls("commits").at(-1)?.params, {}));
	Trail.last!.says({ parts: { commits: { ...commits(), since: 0 } } });
	await page.screen.findByRole("button", { name: "3 commits" });
	await press("gs");
	await page.screen.findByText("Nothing was pushed since your last review.");
	assert.equal(calls("commits").length, 2);
});

it("says on the overview what fails, why they are here and what others can notice", async () => {
	const facts = {
		checks: [
			{ name: "build", url: "https://ci.test/1" },
			{ name: "lint", url: "javascript:alert(1)" },
		],
		reason: "asked for your review",
		untested: ["charge"],
		api: [
			{
				change: "changed",
				subject: "Charge",
				before: "func Charge()",
				detail: "func Charge(int)",
				breaking: true,
				path: "payments.go",
				line: 31,
			},
		],
		dependencies: [{ change: "added", subject: "github.com/a/one", detail: "v1.1.0", path: "go.mod" }],
	} as const;
	await open({ facts, commits: { commits: commits().commits } });
	await started();
	await page.screen.findByText("asked for your review");
	assert.equal(page.screen.getByRole("link", { name: "build" }).getAttribute("href"), "https://ci.test/1");
	assert.equal(page.screen.queryByRole("link", { name: "lint" }), null);
	await page.user.click(page.screen.getByRole("button", { name: "Write a line on why" }));
	await page.user.keyboard("jq is down{Enter}");
	await eventually(() => assert.deepEqual(calls("why"), [{ method: "why", params: { text: "jq is down" } }]));
	await page.user.keyboard("gs");
	await page.screen.findByText("There is no review of yours among these commits.");
	assert.equal(page.screen.getByRole<HTMLButtonElement>("button", { name: /one.*go\.mod/ }).disabled, true);
	await page.user.click(page.screen.getByRole("button", { name: /Charge.*breaking/ }));
	assert.match(await cursorLine(), /31/);
});

const readme = {
	outline: {
		...shop.outline,
		files: [{ path: "README.md", status: "modified" as const, hunks: ["r1"] }, ...shop.outline.files],
		hunks: { ...shop.outline.hunks, r1: { old: { start: 3, count: 1 }, new: { start: 3, count: 1 } } },
	},
	lines: {
		review: "r",
		engine: "line",
		lines: [
			{ k: "same", o: 1, n: 1, t: "# The shop", r: 0 },
			{ k: "same", o: 2, n: 2, t: "", r: 1 },
			{ k: "del", o: 3, t: "It **sells**.", r: 2 },
			{ k: "add", n: 3, t: "It **sells** and refunds.", r: 2 },
			{ k: "same", o: 4, n: 4, t: "", r: 3 },
			{ k: "same", o: 5, n: 5, t: "![logo](logo.png) ![badge](https://img.test/b.png)", r: 4 },
		],
	},
};
const openReadme = async () => {
	await open({ outline: readme.outline });
	Trail.answers = {
		lines: readme.lines,
		names: { review: "r", names: {}, calls: [] },
		image: { format: "png", data: "aGk=" },
	};
	await started();
	await page.user.keyboard("{Control>}p{/Control}README{Enter}");
};

it("reads a Markdown file as a page, the old words over the new ones, and as source with p", async () => {
	await openReadme();
	const region = await code();
	await page.screen.findByRole("heading", { name: "The shop" });
	const kinds = [...region.querySelectorAll("[data-block]")].map((one) => (one as HTMLElement).dataset.kind);
	assert.deepEqual(kinds, ["same", "del", "add", "same"]);
	await eventually(() => assert.equal(region.querySelector("img")?.getAttribute("src"), "data:image/png;base64,aGk="));
	assert.deepEqual(calls("image"), [{ method: "image", params: { path: "logo.png", side: "head" } }]);
	assert.match(region.textContent, /badge is on img\.test, not loaded/);
	assert.equal(region.querySelector("[data-block][data-cursor]")?.textContent.includes("refunds"), true);
	await press("cc");
	await page.user.keyboard("why?{Control>}s{/Control}");
	await eventually(() =>
		assert.deepEqual(calls("draft")[0]?.params, {
			path: "README.md",
			side: "head",
			line: 3,
			kind: "blocking",
			body: "why?",
		}),
	);
	await press("{Escape}p");
	assert.match(await cursorLine(), /It \*\*sells\*\* and refunds/);
});

it("finds text in the file, and goes on with n and N", async () => {
	await open();
	await started();
	await press("]s/charge{Enter}");
	const first = await cursorLine();
	assert.match(first, /charge/);
	await press("n");
	assert.notEqual(await cursorLine(), first);
	await press("N");
	assert.equal(await cursorLine(), first);
});

it("finds a function by some of its letters", async () => {
	await open();
	await started();
	await page.user.keyboard("{Control>}p{/Control}plaor{Enter}");
	assert.match(await cursorLine(), /func placeOrder/);
});

it("keeps a note on a line that nobody else gets", async () => {
	await open();
	await started();
	await press("]sgn");
	await page.user.keyboard("ask bo{Control>}s{/Control}");
	await eventually(() => assert.equal((calls("note")[0]?.params as { body?: string })?.body, "ask bo"));
	const { path, side, line } = calls("note")[0]!.params as { path: string; side: "head"; line: number };
	Trail.last!.says({ parts: { notes: [{ id: "n1", path, side, line, body: "ask bo" }] } });
	await page.screen.findByRole("button", { name: "✎ ask bo" });
	await press("gn");
	await page.user.click(await page.screen.findByRole("button", { name: "Delete it" }));
	await eventually(() => assert.deepEqual(calls("note").at(-1)?.params, { id: "n1", body: "" }));
	assert.deepEqual(calls("draft", "post"), []);
});
