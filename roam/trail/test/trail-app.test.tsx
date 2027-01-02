import assert from "node:assert/strict";
import { afterEach, beforeEach, it } from "node:test";
import { allow, constant, BACKGROUND_CONTEXT as context } from "@earendil-works/pi-roam/v1";
import { ids } from "@earendil-works/pi-roam/v1/testing";
import { type PageStandIns, pageStandIns } from "@earendil-works/pi-roam/v1/testing/page";
import { PageView, usePageView } from "@earendil-works/pi-roam/v1/web";
import type { CardArgs } from "@earendil-works/pi-roam/v1/web/transcript";
import { Discussed, MyTrail, TrailApp } from "../own.ts";
import { SuggestItem } from "../suggest-card.tsx";
import { show } from "../suggestions.ts";
import { DiscussedBody, SharedCodeNote } from "../trail-app.tsx";
import trailWeb from "../web.tsx";

function Page() {
	return <PageView current page={usePageView()} />;
}

const RealSocket = globalThis.WebSocket;
/** The list's socket, which hears nothing. */
class QuietSocket extends EventTarget {
	static opened = 0;
	constructor() {
		super();
		QuietSocket.opened++;
	}
	send() {}
	close() {}
}
let page: PageStandIns;
let calls: unknown[];

const SESSION = ids.session("review");

const open = async (saved: boolean, shown = <Page />) => {
	calls = [];
	QuietSocket.opened = 0;
	globalThis.WebSocket = window.WebSocket = QuietSocket as unknown as typeof WebSocket;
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
									review: async () => ({ url: "" }),
									chatOf: async () => ({ session: null }),
									pullOf: async () => ({ pull: null }),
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

it("asks for a token first, sends it once and opens the list", async () => {
	await open(false);
	await page.user.type(await page.screen.findByLabelText("Token for github.com"), "github_pat_1");
	assert.equal(QuietSocket.opened, 0);
	await page.user.click(page.screen.getByRole("button", { name: "Save" }));
	await page.screen.findByText("Reading your pull requests");
	assert.deepEqual(calls, [{ host: "github.com", token: "github_pat_1" }]);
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

it("answers the agent's suggestions from the chat while their review is open", async () => {
	const args: CardArgs = {
		kind: "object",
		value: {
			comments: [
				{ path: "total.go", line: 3, text: "Round up?" },
				{ thread: "T1", text: "Fixed." },
			],
		},
	} as const;
	const answered: unknown[] = [];
	const answer = (...given: unknown[]) => void answered.push(given);
	const waiting = { id: "a", text: "Round up?", state: "open" } as const;
	const kept = { id: "b", text: "Fixed.", state: "kept" } as const;
	show(SESSION, { suggestions: [waiting, kept], answer });
	await open(true, <SuggestItem call={{ args, session: SESSION }} />);
	await page.user.click(await page.screen.findByRole("button", { name: "Keep" }));
	assert.deepEqual(answered, [["a", "keep"]]);
	assert.equal(page.screen.getAllByText("Kept as a draft").length, 1);

	show(SESSION, { suggestions: [{ ...waiting, state: "discarded" }, kept], answer });
	await page.screen.findByText("Discarded");
	show(SESSION, undefined);
	while (page.screen.queryByText("Discarded") !== null) await new Promise((resolve) => setTimeout(resolve, 5));
	page.screen.getByText("Round up?");
});
