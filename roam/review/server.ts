import { defineFacet } from "@earendil-works/pi-roam/v1";
import { serveSelections, thingServer, workspaceServer } from "@earendil-works/pi-roam/v1/server";
import { ReviewTarget } from "../trail/review-messages.ts";
import { ReviewKind, Shelf, Shelves } from "./contract.ts";
import { reviewPlugin } from "./plugin.ts";

const Target = reviewPlugin.thingValue(ReviewKind, "target", { version: 1, schema: ReviewTarget, empty: {} });

export default defineFacet((host) => {
	workspaceServer(host, Shelf, { making: async () => ({ private: true }) });
	serveSelections(host, [Shelves]);
	thingServer(host, ReviewKind, {
		values: [Target],
		implement: ({ thing, self }) => {
			const target = Target.at(self, thing);
			return { target: () => target.value };
		},
		making: async ({ thing, input }, ctx) => {
			await Target.start(thing, input.target, ctx);
		},
	});
});
