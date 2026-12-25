import assert from "node:assert/strict";
import { afterEach, beforeEach, it } from "node:test";
import { allow, constant, BACKGROUND_CONTEXT as context, invalid } from "@earendil-works/pi-roam/v1";
import { ids } from "@earendil-works/pi-roam/v1/testing";
import { type PageStandIns, pageStandIns } from "@earendil-works/pi-roam/v1/testing/page";
import { PageView, usePageView } from "@earendil-works/pi-roam/v1/web";
import { messages } from "../messages.ts";
import { Reviewer, TrailApp } from "../own.ts";
import trailWeb from "../web.tsx";

const SAME = Array.from({ length: 10 }, (_, i) => `same ${i + 1}`);

function Page() {
	return <PageView current page={usePageView()} />;
}

let page: PageStandIns;
let crashed = false;
let opens = 0;
beforeEach(async () => {
	crashed = false;
	opens = 0;
	page = await pageStandIns(
		{
			tree: { workspace: ids.workspace("pi"), kind: ids.kind("pi.things.pi"), name: "Root" },
			serve: [
				{
					serve: (host) =>
						host.serve(
							Reviewer,
							() => ({
								open: async () => ({
									review: `run/r${++opens}`,
									files: [
										{ path: "store/orders.go", status: "modified" as const, binary: false },
										{ path: "logo.png", status: "added" as const, binary: true },
									],
								}),
								fileDiff: async () => {
									if (crashed) {
										throw invalid("args", "trail: stopped", {
											message: messages.message("trailSays", "trail-server stopped"),
										});
									}
									return {
										oldLines: [...SAME, "return nil"],
										newLines: [...SAME, "return tx.Commit()"],
										rows: [...SAME, ""].map((_, i): [number, number] => [i + 1, i + 1]),
										oldChanges: [{ line: 11, spans: [[7, 10]] }],
										newChanges: [{ line: 11, spans: [[7, 18]] }],
									};
								},
							}),
							{ admit: () => constant(allow({})) },
						),
				},
			],
			builtIns: ["things", "home"],
			facets: [{ name: "gefersonhess.trail", facet: trailWeb }],
			address: `/?app=${TrailApp}`,
		},
		context,
	);
	page.render(<Page />);
	await page.user.type(await page.screen.findByLabelText(/Folder of the repository/), "/work/api");
	await page.user.click(page.screen.getByRole("button", { name: "Open review" }));
	await page.screen.findByText("2 files changed");
});
afterEach(() => page.close(context));

it("shows a file's diff, its unchanged lines folded until asked for", async () => {
	await page.user.click(page.screen.getByRole("button", { name: /orders\.go/ }));
	await page.screen.findByText("tx.Commit()", { selector: "b" });
	await page.screen.findByText("nil", { selector: "b" });
	assert.ok(page.screen.queryByText("same 7") === null, "folded");
	await page.user.click(page.screen.getByRole("button", { name: "Show 7 unchanged lines" }));
	await page.screen.findByText("same 7");
	assert.deepEqual(page.errors, []);
});

it("says a binary file has no lines, and asks for no diff", async () => {
	crashed = true;
	await page.user.click(page.screen.getByRole("button", { name: /logo\.png/ }));
	await page.screen.findByText(/binary file/);
});

it("says why trail-server stopped, and opens the review again", async () => {
	crashed = true;
	await page.user.click(page.screen.getByRole("button", { name: /orders\.go/ }));
	await page.screen.findByText("trail-server stopped");
	crashed = false;
	await page.user.click(page.screen.getByRole("button", { name: "Open again" }));
	await page.screen.findByText("tx.Commit()", { selector: "b" });
	assert.equal(opens >= 2, true);
});
