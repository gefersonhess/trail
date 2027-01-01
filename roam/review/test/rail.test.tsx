import assert from "node:assert/strict";
import { afterEach, it } from "node:test";
import { allow, constant, BACKGROUND_CONTEXT as context, type WorkspaceId } from "@earendil-works/pi-roam/v1";
import { ids } from "@earendil-works/pi-roam/v1/testing";
import { type PageStandIns, pageStandIns } from "@earendil-works/pi-roam/v1/testing/page";
import { MyTrail } from "../../trail/own.ts";
import { MyReviews, type Ongoing } from "../contract.ts";
import { TrailSection } from "../rail.tsx";
import reviewWeb from "../web.tsx";

const PI = ids.workspace("pi");
const pull = (number: number) => ({ host: "github.com", repo: "acme/shop", number });
const review = (number: number, name: string): Ongoing => ({
	workspace: ids.workspace("shelf"),
	thing: ids.thing(`review-${number}`),
	target: { pull: pull(number) },
	name,
	seen: 3,
	total: 9,
	waiting: 0,
	drafts: 0,
	suggested: 0,
	sent: false,
});

let page: PageStandIns;
let tell: (reviews: Ongoing[], waiting: number[]) => void;

const open = async () => {
	page = await pageStandIns(
		{
			tree: { workspace: PI, kind: ids.kind("pi.things.pi"), name: "Root" },
			serve: [
				{
					serve: (host) => {
						const admit = { admit: () => constant(allow({ person: ids.person("ana") })) };
						const reviews: { set?: (to: Ongoing[]) => void } = {};
						const needs: { set?: (to: number[]) => void } = {};
						tell = (now, waiting) => {
							reviews.set?.(now);
							needs.set?.(waiting);
						};
						host.serve(
							MyReviews,
							(_params, _principal, _admitted, own) => {
								const now = own.writable([review(12, "#12 Retry failed payments"), review(13, "#13 Add tax")]);
								reviews.set = (to) => now.set(to);
								return {
									reviews: own.derive([now], ([all]) => all),
									shelf: constant(null),
									place: async () => ({ workspace: PI }),
									open: async () => ({ workspace: PI, thing: ids.thing("review-12") }),
									tell: async () => null,
									remove: async ({ thing }) => {
										now.set(now.value.filter((one) => one.thing !== thing));
										return null;
									},
								};
							},
							admit,
						);
						host.serve(
							MyTrail,
							(_params, _principal, _admitted, own) => {
								const numbers = own.writable<number[]>([]);
								needs.set = (to) => numbers.set(to);
								return {
									hosts: constant([{ host: "github.com", saved: true }]),
									terminal: constant(false),
									discussedIn: constant([]),
									waiting: own.derive([numbers], ([now]) => ({
										count: now.length,
										first: now.map((number) => ({
											name: `acme/shop#${number}`,
											title: "Add tax",
											reason: "review requested",
											pull: pull(number),
										})),
									})),
									review: async () => ({ url: "" }),
									chatOf: async () => ({ session: null }),
									pullOf: async () => ({ pull: null }),
									saveToken: async () => null,
									removeToken: async () => null,
									sawReviews: async () => null,
								};
							},
							admit,
						);
					},
				},
			],
			builtIns: ["things"],
			facets: [{ name: "gefersonhess.review", facet: reviewWeb }],
		},
		context,
	);
	page.render(<TrailSection root={PI as WorkspaceId} />);
	await page.screen.findByText("#12 Retry failed payments");
};
afterEach(async () => {
	localStorage.clear();
	await page.close(context);
});

const rows = () => page.screen.getAllByRole("link").map(({ textContent }) => textContent);

it("counts the ongoing reviews, and changes as they do", async () => {
	await open();
	assert.deepEqual(rows(), ["Trail2", "#12 Retry failed payments3 of 9", "#13 Add tax3 of 9"]);
	tell([review(13, "#13 Add tax")], [13]);
	await page.screen.findAllByRole("img", { name: "Needs you" });
	assert.deepEqual(rows(), ["Trail●1", "#13 Add tax●3 of 9"]);
});

it("stays folded once it was folded", async () => {
	await open();
	await page.user.click(page.screen.getByRole("button", { name: "Ongoing reviews" }));
	assert.deepEqual(rows(), ["Trail2"]);
	assert.equal(localStorage.getItem("gefersonhess.review.open"), "no");
});

it("takes a review off the list", async () => {
	await open();
	await page.user.click(page.screen.getByRole("button", { name: "Remove from your reviews: #13 Add tax" }));
	await page.screen.findByText("1");
	assert.deepEqual(rows(), ["Trail1", "#12 Retry failed payments3 of 9"]);
});
