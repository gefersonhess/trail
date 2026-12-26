import assert from "node:assert/strict";
import { afterEach, beforeEach, it } from "node:test";
import { allow, constant, BACKGROUND_CONTEXT as context } from "@earendil-works/pi-roam/v1";
import { ids } from "@earendil-works/pi-roam/v1/testing";
import { type PageStandIns, pageStandIns } from "@earendil-works/pi-roam/v1/testing/page";
import { PageView, usePageView } from "@earendil-works/pi-roam/v1/web";
import type { CardArgs } from "@earendil-works/pi-roam/v1/web/transcript";
import { Discussed, MyTrail, TrailApp } from "../own.ts";
import type { Box, FromPage, Parts, Row, ToPage } from "../screen-messages.ts";
import { SuggestItem } from "../suggest-card.tsx";
import { DiscussedBody, SharedCodeNote, TrailPaneView } from "../trail-app.tsx";
import trailWeb from "../web.tsx";

function Page() {
	return <PageView current page={usePageView()} />;
}

/** The server's end of the screens the page opens. */
class FakeSocket extends EventTarget {
	static readonly OPEN = 1;
	static opened: FakeSocket[] = [];
	readyState = 0;
	readonly sent: unknown[] = [];
	readonly url: string;
	onopen?: () => void;
	onmessage?: (event: { data: string }) => void;
	onclose?: (event: { code: number }) => void;

	constructor(url: string | URL) {
		super();
		this.url = String(url);
		FakeSocket.opened.push(this);
		setTimeout(() => {
			this.readyState = 1;
			this.onopen?.();
		});
	}
	send(text: string): void {
		this.sent.push(JSON.parse(text));
	}
	close(): void {
		this.readyState = 3;
	}
	says(message: ToPage): void {
		this.onmessage?.({ data: JSON.stringify(message) });
	}
}

const RealSocket = globalThis.WebSocket;
let page: PageStandIns;
let calls: unknown[];

const SESSION = ids.session("review");

const open = async (saved: boolean, shown = <Page />) => {
	calls = [];
	FakeSocket.opened = [];
	globalThis.WebSocket = window.WebSocket = FakeSocket as unknown as typeof WebSocket;
	page = await pageStandIns(
		{
			tree: { workspace: ids.workspace("pi"), kind: ids.kind("pi.things.pi"), name: "Root" },
			serve: [
				{
					serve: (host) =>
						host.serve(
							MyTrail,
							(_params, _principal, _admitted, own) => {
								const hosts = own.writable([{ host: "github.com", saved }]);
								return {
									hosts: own.derive([hosts], ([now]) => now),
									terminal: constant(false),
									discussedIn: constant([SESSION]),
									screen: async ({ tab, session }) => ({
										url: `/x/gefersonhess.trail/screen/${tab}${session === undefined ? "" : `/${session}`}?once=${calls.length}`,
									}),
									saveToken: async (given) => {
										calls.push(given);
										hosts.set([{ host: "github.com", saved: true }]);
										return null;
									},
									waiting: constant({ count: 0, first: [] }),
									sawReviews: async () => null,
									removeToken: async () => null,
								};
							},
							{ admit: () => constant(allow({ person: ids.person("ana") })) },
						),
				},
			],
			builtIns: ["things", "home"],
			facets: [{ name: "gefersonhess.trail", facet: trailWeb }],
			address: `/?app=${TrailApp}`,
		},
		context,
	);
	page.render(shown);
};
beforeEach(() => sessionStorage.clear());
afterEach(async () => {
	await page.close(context);
	globalThis.WebSocket = window.WebSocket = RealSocket;
});

const socket = () =>
	page.screen.findByLabelText("Trail's screen", { selector: "textarea" }).then(async () => {
		while (FakeSocket.opened.at(-1)?.readyState !== 1) await new Promise((resolve) => setTimeout(resolve, 5));
		return FakeSocket.opened.at(-1)!;
	});

it("asks for a token first, sends it once and opens the screen", async () => {
	await open(false);
	await page.user.type(await page.screen.findByLabelText("Token for github.com"), "github_pat_1");
	assert.equal(FakeSocket.opened.length, 0);
	await page.user.click(page.screen.getByRole("button", { name: "Save" }));
	assert.match((await socket()).url, /\/x\/gefersonhess\.trail\/screen\/[a-z0-9-]+\?/);
	assert.deepEqual(calls, [{ host: "github.com", token: "github_pat_1" }]);
});

const HEAD = { tabs: ["inbox", "review"], tab: 1, title: "#7 Add tax", meta: ["marta"], send: true } as const;
const FOOT = { name: "diff", keys: [["cc", "comment"]], global: [["?", "keys"]] } as const;
const box = (name: string, rows: readonly Row[], selected = -1): Box => ({
	name,
	title: name,
	tone: "neutral",
	h: 10,
	rows,
	selected,
});
const REVIEW = {
	head: HEAD,
	foot: FOOT,
	notes: [],
	suggestions: [],
	popup: null,
	columns: [
		{ w: 30, boxes: 1 },
		{ w: 90, boxes: 1 },
	],
	box0: box("review", [{ s: [["total", ""]] }]),
	box1: box("diff", [{ s: [["old", "del-text"]] }, { s: [["new", "add-text bold"]] }]),
} satisfies Parts;

it("draws the parts that changed and keeps the rest", async () => {
	await open(true);
	const trail = await socket();
	trail.says({ page: REVIEW });
	await page.screen.findByText("old");
	page.screen.getByText("#7 Add tax");
	trail.says({ page: { box1: box("diff", [{ s: [["newer", "add-text"]] }]) } });
	assert.equal((await page.screen.findByText("newer")).dataset.style, "add-text");
	page.screen.getByText("total");
	assert.equal(page.screen.queryByText("old"), null);
});

it("draws a picture a row at a time, and lets go of it", async () => {
	const made: Blob[] = [];
	const freed: string[] = [];
	const { createObjectURL, revokeObjectURL } = URL;
	URL.createObjectURL = (blob: Blob) => `blob:${made.push(blob)}`;
	URL.revokeObjectURL = (url) => void freed.push(url);
	try {
		await open(true);
		const trail = await socket();
		const rows: readonly Row[] = [0, 1].map((row) => ({ s: [["", "", 40, [7, row]]] }));
		trail.says({ page: { ...REVIEW, box1: box("diff", rows), pic7: { png: btoa("\x89PNG"), cols: 40, rows: 2 } } });
		await page.screen.findByText("total");
		const images = () => [...document.querySelectorAll<HTMLImageElement>('[data-name="diff"] img')];
		const url = `blob:${made.length}`;
		assert.deepEqual(
			images().map(({ src, style }) => [src, style.marginBlockStart]),
			[
				[url, "calc(0 * var(--trail-row))"],
				[url, "calc(-1 * var(--trail-row))"],
			],
		);
		assert.equal(made[0]!.type, "image/png");
		assert.deepEqual([...new Uint8Array(await made[0]!.arrayBuffer())], [0x89, 0x50, 0x4e, 0x47]);
		trail.says({ page: { box1: box("diff", [{ s: [["text", ""]] }]), pic7: null } });
		await page.screen.findByText("text");
		assert.deepEqual([images().length, freed.at(-1), freed.length], [0, url, made.length]);
	} finally {
		Object.assign(URL, { createObjectURL, revokeObjectURL });
	}
});

it("says which row of which box the mouse is on", async () => {
	await open(true);
	const trail = await socket();
	trail.says({ page: REVIEW });
	await page.user.pointer([
		{ keys: "[MouseLeft>]", target: await page.screen.findByText("old") },
		{ target: page.screen.getByText("new") },
		{ keys: "[/MouseLeft]" },
	]);
	const mouse = trail.sent.flatMap((sent) => (sent as FromPage).mouse ?? []);
	assert.deepEqual(
		mouse.map(({ did, box, row }) => [did, box, row]),
		[
			["press", 1, 0],
			["drag", 1, 1],
		],
	);
	await page.user.click(page.screen.getByText("inbox"));
	assert.equal((trail.sent.at(-1) as FromPage).mouse?.tab, 0);
});

it("offers what can be done with the selected lines, under them", async () => {
	await open(true);
	const trail = await socket();
	const rows: readonly Row[] = [{ s: [["one", ""]] }, { s: [["two", ""]] }, { s: [["three", ""]] }];
	trail.says({ page: { ...REVIEW, box1: box("diff", rows, 1) } });
	const menu = await page.screen.findByRole("menu");
	const text = page.screen.getByText("one").closest("section")?.textContent ?? "";
	assert.ok(text.indexOf("two") < text.indexOf("ask agent") && text.indexOf("ask agent") < text.indexOf("three"));
	await page.user.click(page.screen.getByRole("menuitem", { name: "c comment" }));
	assert.deepEqual(trail.sent.at(-1), { input: "cc" });
	trail.says({ page: { popup: { ...box("comment", [{ s: [["why", ""]] }]), under: 1, w: 60 } } });
	await page.screen.findByRole("dialog", { name: "comment" });
	assert.equal(menu.isConnected, false, "the box takes the menu's place");
});

it("sends what is typed and pasted", async () => {
	await open(true);
	const trail = await socket();
	const field = page.screen.getByLabelText("Trail's screen", { selector: "textarea" });
	field.focus();
	await page.user.keyboard("j{Escape}{Control>}d{/Control}");
	await page.user.paste("two\nlines");
	assert.deepEqual(trail.sent, [
		{ light: false },
		{ input: "j" },
		{ input: "\x1b" },
		{ input: "\x04" },
		{ input: "\x1b[200~two\nlines\x1b[201~" },
	]);
});

it("says why trail ended, and starts it again when asked", async () => {
	await open(true);
	(await socket()).says({ end: true, error: "trail stopped (exit code 2)." });
	await page.screen.findByText("trail stopped (exit code 2).");
	await page.user.click(page.screen.getByRole("button", { name: "Open trail" }));
	while (FakeSocket.opened.length < 2) await new Promise((resolve) => setTimeout(resolve, 5));
	assert.equal(new URL(FakeSocket.opened[1]!.url).pathname, new URL(FakeSocket.opened[0]!.url).pathname);
});

it("shows a pull request's chat beside the review, and keeps it over a reload", async () => {
	const chat = { pi: "p", session: SESSION, name: "acme/shop#7", write: false } as const;
	await open(true);
	const trail = await socket();
	trail.says({ page: REVIEW });
	const { href } = location;
	trail.says({ chat });
	const panel = await page.screen.findByRole("region", { name: "acme/shop#7" });
	page.screen.getByText("#7 Add tax");
	assert.equal(location.href, href, "the person stays in Trail");

	const field = page.screen.getByLabelText("Trail's screen", { selector: "textarea" });
	page.screen.getByRole("link", { name: "open in Pi Roam" }).focus();
	await page.user.keyboard("{Escape}");
	assert.equal(document.activeElement, field);
	assert.ok(panel.isConnected);
	assert.ok(!trail.sent.some((sent) => (sent as FromPage).input !== undefined), "trail doesn't hear that key");

	page.render(null);
	page.render(<Page />);
	(await page.screen.findByRole("link", { name: "open in Pi Roam" })).focus();
	await page.user.keyboard("{Shift>}{Escape}{/Shift}");
	assert.equal(page.screen.queryByRole("region", { name: "acme/shop#7" }), null);
});

it("opens a screen of the session it is beside", async () => {
	await open(true, <TrailPaneView session={SESSION} />);
	assert.ok(new URL((await socket()).url).pathname.endsWith(`/${SESSION}`));
});

it("warns before a session with code in it is shared, and only then", async () => {
	const warning = /Everyone you let in here can read it/;
	await open(true, <SharedCodeNote workspace={ids.workspace("review")} />);
	await page.screen.findByText(warning);
	page.render(<SharedCodeNote workspace={ids.workspace("another")} />);
	while (page.screen.queryByText(warning) !== null) await new Promise((resolve) => setTimeout(resolve, 5));
});

it("links a discussed pull request only to a web page", async () => {
	const body = (url: string) => (
		<DiscussedBody
			entry={{
				kind: Discussed.kind,
				data: { pull: "acme/shop#7", title: "Tax", url, about: "total.go, line 3", material: "+tax", text: "Why?" },
			}}
		/>
	);
	await open(true, body("https://github.com/acme/shop/pull/7"));
	const link = await page.screen.findByRole("link", { name: "acme/shop#7 Tax" });
	assert.equal(link.getAttribute("href"), "https://github.com/acme/shop/pull/7");
	page.screen.getByText("Why?");
	page.render(body("javascript:alert(1)"));
	while (page.screen.queryByRole("link") !== null) await new Promise((resolve) => setTimeout(resolve, 5));
});

it("answers the agent's suggestions from the chat while Trail is open beside it", async () => {
	const args: CardArgs = {
		kind: "object",
		value: {
			comments: [
				{ path: "total.go", line: 3, text: "Round up?" },
				{ thread: "T1", text: "Fixed." },
			],
		},
	} as const;
	const chat = (trail: boolean) => (
		<>
			<SuggestItem call={{ args, session: SESSION }} />
			{trail ? <TrailPaneView session={SESSION} /> : null}
		</>
	);
	await open(true, chat(true));
	const trail = await socket();
	const waiting = { id: "a", path: "total.go", text: "Round up?", state: "open" } as const;
	const kept = { id: "b", path: "total.go", text: "Fixed.", state: "kept" } as const;
	trail.says({ page: { ...REVIEW, suggestions: [waiting, kept] } });
	await page.user.click(await page.screen.findByRole("button", { name: "Keep" }));
	assert.deepEqual(trail.sent.at(-1), { finding: { id: "a", do: "keep" } });
	assert.equal(page.screen.getAllByText("Kept as a draft").length, 1);

	trail.says({ page: { suggestions: [{ ...waiting, state: "discarded" }, kept] } });
	await page.screen.findByText("Discarded");
	page.render(chat(false));
	while (page.screen.queryByText("Discarded") !== null) await new Promise((resolve) => setTimeout(resolve, 5));
	page.screen.getByText("Round up?");
});

it("toggles rail position, clicks footer key hints, and applies theme palette variables", async () => {
	await open(true);
	const trail = await socket();
	trail.says({
		page: {
			...REVIEW,
			head: {
				...HEAD,
				railPosition: "sidebar",
				theme: "catppuccin-mocha",
				palette: { bg: "#1E1E2E", text: "#CDD6F4" },
			},
		},
	});
	const toggle = await page.screen.findByRole("button", { name: /Tree: Sidebar/ });
	const themed = toggle.closest("[data-theme]");
	assert.equal(themed?.getAttribute("data-theme"), "catppuccin-mocha");
	assert.equal((themed as HTMLElement | null)?.style.getPropertyValue("--trail-bg"), "#1E1E2E");

	await page.user.click(toggle);
	assert.deepEqual(trail.sent.at(-1), { input: "|" });

	await page.user.click(page.screen.getByRole("button", { name: "cc comment" }));
	assert.deepEqual(trail.sent.at(-1), { input: "cc" });
});

it("draws structured call-tree rows with SVG icons, spine guides and diff pills", async () => {
	await open(true);
	const trail = await socket();
	const treeRows: readonly Row[] = [
		{ s: [["main", ""]], tree: { role: "entry", method: "main", route: true } },
		{
			s: [["markHealthy", ""]],
			tree: {
				role: "changed",
				spine: "last",
				depth: 1,
				route: true,
				active: true,
				method: "markHealthy",
				recv: "FallbackDB",
				add: 3,
				del: 1,
			},
		},
	];
	trail.says({ page: { ...REVIEW, box0: box("review", treeRows) } });
	const method = await page.screen.findByText("markHealthy");
	const row = method.closest("[data-active]");
	assert.ok(row !== null, "active tree row has data-active");
	page.screen.getByText("FallbackDB.");
	page.screen.getByText("+3");
	page.screen.getByText("-1");
});
