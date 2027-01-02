import {
	arr,
	bool,
	editor,
	int,
	method,
	NAME_MAX,
	nullable,
	obj,
	PersonId,
	Server,
	type Static,
	str,
	ThingId,
	viewer,
	WorkspaceId,
} from "@earendil-works/pi-roam/v1";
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
/** The pull requests to review, shown where the reviews are kept so that Pi Roam's sidebar stays. */
export const PullsView = reviewPlugin.view("pulls");
export const ReviewView = reviewPlugin.view("review");

const Place = { workspace: WorkspaceId, thing: ThingId };
const Progress = {
	seen: int({ min: 0 }),
	total: int({ min: 0 }),
	/** The threads whose last word is somebody else's. */
	waiting: int({ min: 0 }),
	/** The comments that go out with the review. */
	drafts: int({ min: 0 }),
	/** What the agent suggests and the person didn't answer yet. */
	suggested: int({ min: 0 }),
	/** A review went out at the commit on screen. */
	sent: bool(),
};
const Ongoing = obj({ ...Place, target: ReviewTarget, name: str(), ...Progress });
export type Ongoing = Static<typeof Ongoing>;

/** A person's ongoing reviews: each pull request or folder once. */
export const MyReviews = reviewPlugin.remote("mine", {
	version: 1,
	params: {},
	hostAddress: () => Server(),
	admission: obj({ person: PersonId }),
	state: {
		reviews: arr(Ongoing),
		/** Where they are kept, once one was made. */
		shelf: nullable(WorkspaceId),
	},
	methods: {
		/** The place for their reviews, which shows the pull requests they can review. */
		place: method(obj({}), obj({ workspace: WorkspaceId })),
		/** The review of `target`, made when they have none. */
		open: method(obj({ target: ReviewTarget, name: str({ min: 1, max: NAME_MAX }) }), obj(Place)),
		/** What the page learned of a review of theirs by opening it. */
		tell: method(
			obj({
				thing: ThingId,
				name: str({ min: 1, max: NAME_MAX }),
				...Progress,
				/** Its pull request was merged or closed: it leaves the list. */
				over: bool(),
			}),
		),
		remove: method(obj({ thing: ThingId })),
	},
});
