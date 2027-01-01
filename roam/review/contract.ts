import { editor, obj, viewer } from "@earendil-works/pi-roam/v1";
import { ReviewTarget } from "../trail/review-messages.ts";
import { messages } from "./messages.ts";
import { reviewPlugin } from "./plugin.ts";

/** Where a person's reviews and their chats are kept: a place of their own. */
export const Shelf = reviewPlugin.workspace("shelf", { leaf: false, make: { atLeast: editor }, input: obj({}) });

/** One ongoing review. What is seen and written in it is Trail's, per person; this says what it is of. */
export const ReviewKind = reviewPlugin.thing("review", {
	version: 1,
	make: { atLeast: editor },
	input: obj({ target: ReviewTarget }),
	state: { target: ReviewTarget },
	methods: {},
	ticks: { read: { label: messages.message("read"), for: "people", gives: ["target"], atLeast: viewer } },
});
export const ReviewView = reviewPlugin.view("review");

export const Shelves = reviewPlugin.selection("shelves", {
	kinds: [Shelf],
	depth: "below",
	sort: [{ by: "touchedAt", dir: "desc" }],
});
