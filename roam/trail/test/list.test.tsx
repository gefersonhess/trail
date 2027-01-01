import assert from "node:assert/strict";
import { afterEach, beforeEach, it } from "node:test";
import { allow, constant, BACKGROUND_CONTEXT as context } from "@earendil-works/pi-roam/v1";
import { ids } from "@earendil-works/pi-roam/v1/testing";
import { type PageStandIns, pageStandIns } from "@earendil-works/pi-roam/v1/testing/page";
import { MyReviews, type Ongoing } from "../../review/contract.ts";
import reviewWeb from "../../review/web.tsx";
import type { DiscussionParts, GitHubDiscussion, ToDiscussionPage } from "../discussion-messages.ts";
import type { ListHost, ListParts, ListPull, ToListPage } from "../list-messages.ts";
import { MyTrail } from "../own.ts";
import { TrailPreferences } from "../preferences.tsx";
import type { FromReviewPage, ReviewCall } from "../review-messages.ts";
import { TrailAppView } from "../trail-app.tsx";
import trailWeb from "../web.tsx";

/** trail's end of the page's socket. */
class Trail extends EventTarget {
	static readonly OPEN = 1;
	static last: Trail;
	static parts: Partial<ListParts & DiscussionParts>;
	static error: string | undefined;
	static calls: ReviewCall[] = [];
	readyState = 0;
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
		Trail.calls.push(call);
		const { error } = Trail;
		setTimeout(() => this.says({ result: { id: call.id, ...(error === undefined ? { value: {} } : { error }) } }));
	}
	close(): void {
		this.readyState = 3;
	}
	says(message: ToListPage | ToDiscussionPage): void {
		this.onmessage?.({ data: JSON.stringify(message) });
	}
}

const pull = (number: number, title: string, more: Partial<ListPull> = {}): ListPull => ({
	host: "github.com",
	repo: "acme/shop",
	number,
	title,
	author: "marta",
	url: `https://github.com/acme/shop/pull/${number}`,
	section: "requested",
	tone: "new",
	event: "new",
	updated: "2026-12-30T10:00:00Z",
	...more,
});
const pulls: readonly ListPull[] = [
	pull(88, "Retry failed payments", {
		section: "waiting",
		event: "2 replies",
		tone: "urgent",
		reason: "jonas replied",
	}),
	pull(91, "Add tax", { checks: "failure", failing: ["unit"], body: "Adds **tax**." }),
	pull(7, "Rename hooks", { repo: "acme/hooks", section: "yours" }),
	pull(60, "Old work", { section: "done" }),
];
const repo = { watch: "all", notify: ["requests", "replies", "pushes"], drafts: true, discussions: false } as const;
const hosts: readonly ListHost[] = [
	{
		name: "github.com",
		ai: false,
		listed: true,
		polled: "2026-12-30T10:00:00Z",
		repos: [
			{ name: "acme/shop", ...repo },
			{ name: "acme/hooks", ...repo },
			{ name: "acme/docs", ...repo },
		],
	},
];
const settings = {
	layout: "unified",
	tint: false,
	seenOnScroll: true,
	instructions: "",
	files: [],
	titles: ["dep(*"],
	labels: [],
	authors: [],
} as const;
const ongoing: Ongoing = {
	workspace: ids.workspace("shelf"),
	thing: ids.thing("review-91"),
	target: { pull: { host: "github.com", repo: "acme/shop", number: 91 } },
	name: "#91 Add tax",
	seen: 3,
	total: 9,
	waiting: 0,
	drafts: 0,
	suggested: 0,
	sent: false,
};

const RealSocket = globalThis.WebSocket;
let page: PageStandIns;
let opened: unknown[];

const open = async (parts: Partial<ListParts & DiscussionParts> = {}, shown = <TrailAppView />) => {
	Trail.parts = { list: { pulls }, hosts, settings, ...parts };
	Trail.calls = [];
	Trail.error = undefined;
	opened = [];
	const admit = { admit: () => constant(allow({ person: ids.person("ana") })) };
	page = await pageStandIns(
		{
			tree: { workspace: ids.workspace("pi"), kind: ids.kind("pi.things.pi"), name: "Root" },
			serve: [
				{
					serve: (host) => {
						host.serve(
							MyReviews,
							() => ({
								reviews: constant([ongoing]),
								shelf: constant(null),
								place: async () => ({ workspace: ids.workspace("pi") }),
								open: async (asked) => {
									opened.push(asked);
									return { workspace: ongoing.workspace, thing: ongoing.thing };
								},
								tell: async () => null,
								remove: async () => null,
							}),
							admit,
						);
						host.serve(
							MyTrail,
							() => ({
								hosts: constant([{ host: "github.com", saved: true }]),
								terminal: constant(false),
								discussedIn: constant([]),
								waiting: constant({ count: 0, first: [] }),
								review: async () => ({ url: "/x/gefersonhess.trail/review/one/two" }),
								chatOf: async () => ({ session: null }),
								pullOf: async () => ({ pull: null }),
								saveToken: async () => null,
								removeToken: async () => null,
								sawReviews: async () => null,
							}),
							admit,
						);
					},
				},
			],
			builtIns: ["things", "home"],
			facets: [
				{ name: "gefersonhess.trail", facet: trailWeb },
				{ name: "gefersonhess.review", facet: reviewWeb },
			],
		},
		context,
	);
	page.render(shown);
};
beforeEach(() => {
	globalThis.WebSocket = window.WebSocket = Trail as unknown as typeof WebSocket;
});
afterEach(async () => {
	await page.close(context);
	globalThis.WebSocket = window.WebSocket = RealSocket;
});

const listed = async () => {
	await page.screen.findByRole("listbox");
	(document.querySelector("[tabindex='0']") as HTMLElement).focus();
};
const press = (keys: string) => page.user.keyboard(keys.replaceAll("[", "[["));
const titles = () => page.screen.queryAllByRole("option").map((row) => row.querySelector("strong")!.textContent);
const now = () => page.screen.getByRole("option", { selected: true }).textContent;
const called = () => Trail.calls.map(({ method, params }) => ({ method, params }));
const SHOP = { host: "github.com", repo: "acme/shop" } as const;

it("lists what needs the person first, with how far each review is", async () => {
	await open();
	await listed();
	assert.deepEqual(titles(), ["Retry failed payments", "Add tax", "Rename hooks"]);
	assert.match(now()!, /#88.*2 replies/);
	page.screen.getByText("jonas replied");
	await press("j");
	assert.match(now()!, /#91.*3 of 9 seen/);
	page.screen.getByText(/unit/);
	page.screen.getByText("✗ checks");
});

it("narrows the list to a section, a repository or what was typed", async () => {
	await open();
	await listed();
	await press("3");
	assert.deepEqual(titles(), ["Rename hooks"]);
	await press("5");
	assert.deepEqual(titles(), ["Old work"]);
	await press("]");
	assert.equal(titles().length, 3);
	await press("JJ");
	assert.deepEqual(titles(), ["Retry failed payments", "Add tax"]);
	await press("/tax{Enter}");
	assert.deepEqual(titles(), ["Add tax"]);
	await press("qq");
	assert.equal(titles().length, 3);
	assert.equal(page.screen.queryByRole("button", { name: "acme/docs" }), null);
	await press("a");
	page.screen.getByRole("button", { name: "acme/docs" });
});

it("opens the review of a pull request", async () => {
	await open();
	await listed();
	await press("j{Enter}");
	assert.deepEqual(opened, [{ target: { pull: { ...SHOP, number: 91 } }, name: "#91 Add tax" }]);
});

it("marks, mutes and measures the one under the cursor, and keeps its place", async () => {
	await open();
	await listed();
	await press("dms");
	assert.deepEqual(called(), [
		{ method: "done", params: { ...SHOP, number: 88, done: true } },
		{ method: "mute", params: { ...SHOP, number: 88, muted: true } },
		{ method: "size", params: { ...SHOP, number: 88 } },
	]);
	Trail.last.says({ parts: { list: { pulls: pulls.slice(1) } } });
	await page.screen.findByRole("option", { name: /Add tax/, selected: true });
});

it("says why something didn't work", async () => {
	await open({ hosts: [{ ...hosts[0]!, error: "GitHub says the token expired" }] });
	await listed();
	page.screen.getByText("github.com: GitHub says the token expired");
	Trail.error = "the call paths couldn't be found";
	await press("s");
	await page.screen.findByText("the call paths couldn't be found");
});

it("follows and leaves repositories, and sets what to hear of each", async () => {
	await open();
	await listed();
	await press("R");
	await page.user.type(page.screen.getByLabelText("Add a repository: github.com"), "acme/web{Enter}");
	const added = { ...hosts[0]!, repos: [...hosts[0]!.repos, { name: "acme/web", ...repo }] };
	Trail.last.says({ parts: { hosts: [added] } });
	await page.screen.findByText("Stop following acme/web");
	await page.user.click(page.screen.getByText("Show drafts"));
	await page.user.click(page.screen.getByText("Pushes"));
	await page.user.click(page.screen.getByText("Code may go to the agent"));
	await page.user.click(page.screen.getByText("Stop following acme/web"));
	const WEB = { host: "github.com", repo: "acme/web" };
	assert.deepEqual(called(), [
		{ method: "follow", params: WEB },
		{ method: "repo", params: { ...WEB, drafts: false } },
		{ method: "repo", params: { ...WEB, notify: ["requests", "replies"] } },
		{ method: "host", params: { host: "github.com", ai: true } },
		{ method: "unfollow", params: WEB },
	]);
	await page.user.click(page.screen.getByRole("button", { name: /Back to the list/ }));
	await listed();
});

it("asks for a repository when none is followed", async () => {
	await open({ list: { pulls: [] }, hosts: [{ name: "github.com", ai: false, listed: false, repos: [] }] });
	await page.user.click(await page.screen.findByRole("button", { name: "Add a repository" }));
	page.screen.getByLabelText("Add a repository: github.com");
});

it("changes the person's own settings among their preferences", async () => {
	await open({}, <TrailPreferences />);
	await page.user.click(await page.screen.findByText("Background on changed lines"));
	await page.user.click(page.screen.getByText("Pull requests by title"));
	const box = page.screen.getByRole("textbox", { name: "Pull requests by title" });
	await page.user.type(box, "{Enter}release(*");
	await page.user.click(page.screen.getAllByRole("button", { name: "Save" })[0]!);
	assert.deepEqual(called(), [
		{ method: "settings", params: { tint: true } },
		{ method: "settings", params: { titles: ["dep(*", "release(*"] } },
	]);
});

const said = (id: string, author: string, body: string) => ({
	id,
	author,
	body,
	url: `https://github.com/acme/shop/discussions/418#${id}`,
	at: "2026-12-30T10:00:00Z",
});
const discussion: GitHubDiscussion = {
	read: true,
	title: "Retry twice?",
	url: "https://github.com/acme/shop/discussions/418",
	author: "dan",
	body: "How often do we retry?",
	at: "2026-12-29T10:00:00Z",
	category: "Q&A",
	viewer: "ana",
	threads: [
		{ id: "A", unread: 0, comments: [said("A", "bo", "Once.")] },
		{ id: "B", unread: 2, canAnswer: true, comments: [said("B", "eve", "Twice."), said("B1", "marta", "Sure?")] },
	],
	drafts: [],
	sending: false,
	ai: {},
};
const written = () => called().filter(({ method }) => method !== "read");
const openDiscussion = async (more: Partial<GitHubDiscussion> = {}) => {
	await open({
		list: { pulls: [pull(418, "Retry twice?", { discussion: true })] },
		discussion: { ...discussion, ...more },
	});
	await listed();
	await press("{Enter}");
	await page.screen.findByRole("navigation", { name: "Threads" });
};

it("reads a discussion, what is new first, and goes back to the list", async () => {
	await openDiscussion();
	const rows = () => [...page.screen.getByRole("navigation", { name: "Threads" }).querySelectorAll("button")];
	assert.deepEqual(
		rows().map((row) => row.textContent),
		["danHow often do we retry?", "eve2 newTwice.", "bo1Once."],
	);
	await press("]n");
	page.screen.getByText("Sure?");
	assert.deepEqual(called().at(-1), { method: "read", params: { thread: "B" } });
	await press("q");
	await page.screen.findByRole("listbox");
});

it("replies in a discussion, comments on it and sends the drafts", async () => {
	await openDiscussion();
	await press("]n{Enter}jr");
	await page.user.keyboard("no{Control>}s{/Control}");
	const drafts = [{ id: "d1", thread: "B", body: "@marta no" }];
	Trail.last.says({ parts: { discussion: { ...discussion, drafts } } });
	await page.screen.findByText("@marta no");
	await press("S");
	await press("c");
	await page.user.keyboard("Thanks{Control>}y{/Control}");
	assert.deepEqual(written(), [
		{ method: "draft", params: { thread: "B", body: "@marta no" } },
		{ method: "send", params: {} },
		{ method: "post", params: { body: "Thanks" } },
	]);
});

it("marks the answer, and has the agent write one to keep", async () => {
	const drafts = [{ id: "d1", thread: "B", body: "Twice, see retry.go.", suggested: true }];
	await openDiscussion({ drafts });
	assert.ok((page.screen.getByRole("button", { name: /Nothing to send/ }) as HTMLButtonElement).disabled);
	await press("]nx");
	await page.user.click(page.screen.getByRole("button", { name: "Keep it" }));
	assert.deepEqual(written(), [
		{ method: "answer", params: { thread: "B", answer: true } },
		{ method: "draft", params: { id: "d1", body: "Twice, see retry.go." } },
	]);
});

it("takes no comments on a locked discussion, and says why no agent reads it", async () => {
	await openDiscussion({ locked: true });
	await press("c");
	assert.equal(page.screen.queryByRole("textbox"), null);
	page.screen.getByText(/GitHub takes no new comments/);
	Trail.last.says({ parts: { discussion: { ...discussion, ai: { blocked: "not allowed yet", canAllow: true } } } });
	await page.screen.findByText("not allowed yet");
	assert.equal(page.screen.queryByRole("button", { name: /Suggest an answer/ }), null);
});
