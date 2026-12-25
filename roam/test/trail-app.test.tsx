import assert from "node:assert/strict";
import { afterEach, beforeEach, it } from "node:test";
import { allow, constant, BACKGROUND_CONTEXT as context } from "@earendil-works/pi-roam/v1";
import { ids } from "@earendil-works/pi-roam/v1/testing";
import { type PageStandIns, pageStandIns } from "@earendil-works/pi-roam/v1/testing/page";
import { PageView, usePageView } from "@earendil-works/pi-roam/v1/web";
import { Discussed, MyTrail, TrailApp } from "../own.ts";
import type { ToPage } from "../screen-messages.ts";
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
									discussedIn: constant([SESSION]),
									screen: async ({ tab, session }) => ({
										url: `/x/gefersonhess.trail/screen/${tab}${session === undefined ? "" : `/${session}`}?once=${calls.length}`,
									}),
									saveToken: async (given) => {
										calls.push(given);
										hosts.set([{ host: "github.com", saved: true }]);
										return null;
									},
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

it("draws the rows that changed and keeps the rest", async () => {
	await open(true);
	const trail = await socket();
	trail.says({
		height: 2,
		rows: {
			0: [
				["trail", "1"],
				["⏎", "", 1],
			],
			1: [["old", ""]],
		},
	});
	await page.screen.findByText("old");
	trail.says({ height: 2, rows: { 1: [["new", "38;2;1;2;3"]] } });
	assert.equal((await page.screen.findByText("new")).style.color, "rgb(1, 2, 3)");
	assert.equal(page.screen.getByText("trail").style.fontWeight, "700");
	assert.equal(page.screen.queryByText("old"), null);
});

it("sends what is typed and pasted", async () => {
	await open(true);
	const trail = await socket();
	const field = page.screen.getByLabelText("Trail's screen", { selector: "textarea" });
	field.focus();
	await page.user.keyboard("j{Escape}{Control>}d{/Control}");
	await page.user.paste("two\nlines");
	assert.deepEqual(trail.sent, [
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
