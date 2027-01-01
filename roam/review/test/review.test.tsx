import assert from "node:assert/strict";
import { afterEach, beforeEach, it } from "node:test";
import { BACKGROUND_CONTEXT as context } from "@earendil-works/pi-roam/v1";
import { ids } from "@earendil-works/pi-roam/v1/testing";
import { type PageStandIns, pageStandIns } from "@earendil-works/pi-roam/v1/testing/page";
import type { FromReviewPage, ReviewCall, ToReviewPage } from "../../trail/review-messages.ts";
import { ReviewClient } from "../client.ts";
import { Review } from "../review.tsx";
import reviewWeb from "../web.tsx";
import { shop } from "./shop.ts";

/** trail's end of the page's socket, with a real review behind it. */
class Trail extends EventTarget {
	static readonly OPEN = 1;
	static last: Trail | undefined;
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
		const value = { lines: file?.lines, names: file?.names }[call.method] ?? null;
		setTimeout(() => this.says({ result: { id: call.id, value } } as ToReviewPage));
	}
	close(): void {
		this.readyState = 3;
	}
	says(message: ToReviewPage): void {
		this.onmessage?.({ data: JSON.stringify(message) });
	}
}

const RealSocket = globalThis.WebSocket;
let page: PageStandIns;
let client: ReviewClient;
let again: number;

const open = async (parts: Partial<typeof Trail.parts> = {}) => {
	Trail.parts = { about: shop.about, outline: shop.outline, marks: { seen: [] }, ...parts };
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
