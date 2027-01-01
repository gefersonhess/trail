import {
	arr,
	bool,
	described,
	int,
	method,
	nullable,
	obj,
	oneOf,
	opt,
	PersonId,
	Server,
	SessionId,
	type Static,
	str,
	viewer,
} from "@earendil-works/pi-roam/v1";
import { toolSwitches } from "@earendil-works/pi-roam/v1/harness";
import { messages } from "./messages.ts";
import { trailPlugin } from "./plugin.ts";
import { PageTarget, PullRequest } from "./review-messages.ts";

export const TrailApp = trailPlugin.app("app");

/** A browser tab's own name for its screen, kept over a reload. It picks among one person's screens only. */
export const TabId = str({ pattern: "^[a-z0-9-]{1,64}$" });

/** Where a screen is shown: in that tab, and beside a session's chat or as the app of its own. */
export const ScreenPlace = obj({ tab: TabId, session: opt(SessionId) });

const Host = obj({ host: str(), saved: bool() });
export type Host = Static<typeof Host>;

/** The pull requests that need a person, the first few by name. */
export const Waiting = obj({
	count: int(),
	first: arr(obj({ name: str(), title: str(), reason: str(), pull: opt(PullRequest) })),
});

/** The one row of a person's inbox that says pull requests need them. */
export const ReviewsWaiting = trailPlugin.request("reviews-waiting", {
	version: 1,
	input: obj({ count: int({ min: 1 }) }),
	answer: obj({ tomorrow: bool() }),
	answeredBy: { atLeast: viewer },
	notice: false,
	title: messages.message("waitingTitle"),
	describe: ({ count }) => (count === 1 ? "Trail: 1 review needs you" : `Trail: ${count} reviews need you`),
});

/** What a signed-in person may do with trail: open a screen of their own, and keep their GitHub tokens. */
export const MyTrail = trailPlugin.remote("mine", {
	version: 1,
	params: {},
	hostAddress: () => Server(),
	admission: obj({ person: PersonId }),
	state: {
		hosts: arr(Host),
		/** They have the sign-in of the `trail` in their terminal, and need no token here. */
		terminal: bool(),
		/** The sessions whose agent they sent code to from trail. */
		discussedIn: arr(SessionId),
		waiting: Waiting,
	},
	methods: {
		screen: method(ScreenPlace, obj({ url: str() })),
		/** Where the page follows a review or the list of theirs, open in that tab. */
		review: method(obj({ tab: TabId, target: PageTarget }), obj({ url: str() })),
		/** Their chat for a pull request, when they have one. */
		chatOf: method(PullRequest, obj({ session: nullable(SessionId) })),
		saveToken: method(obj({ host: str(), token: str({ min: 1, max: 1000 }) })),
		removeToken: method(obj({ host: str() })),
		/** Closes their inbox row: they are on the Reviews page. */
		sawReviews: method(),
	},
});

/** The agents' tools, each the last part of its name (docs/adr/0043). */
export const TOOL_SWITCHES = ["read", "diff", "suggest"] as const;
export const TrailTools = trailPlugin.thing("tools", toolSwitches(TOOL_SWITCHES, "Trail"));

export const FilePath = str({ min: 1, max: 4_096 });
export const Said = obj({ text: str() });
const Line = int({ min: 1 });
export const Suggest = obj({
	review: described(str({ min: 1, max: 500 }), "The review's name, from `read`."),
	overview: opt(described(str({ max: 4_000 }), "Two or three sentences on what the change does to the system.")),
	comments: arr(
		obj({
			path: opt(described(FilePath, "The file. Leave it out in a reply.")),
			line: opt(described(Line, "The first line, in the file's new version.")),
			endLine: opt(described(Line, "The last line, when there are several.")),
			thread: opt(described(str({ min: 1, max: 200 }), "The id of an open thread, to suggest a reply in it.")),
			severity: opt(oneOf("blocking", "question", "nit", "note")),
			text: described(str({ min: 1, max: 8_000 }), "The comment, in Markdown."),
			checked: opt(described(str({ max: 500 }), "What you did to be sure: a test you ran, code you read.")),
		}),
	),
});

/** The review a session's agents may read and comment on: the one a person has open in Trail beside its chat. */
export const TrailAgent = trailPlugin.remote("agent", {
	version: 1,
	params: {},
	hostAddress: () => Server(),
	admission: obj({ session: SessionId }),
	state: {},
	methods: {
		read: method(obj({}), Said),
		diff: method(obj({ path: FilePath }), Said),
		suggest: method(Suggest, Said),
	},
});

/** What the transcript shows of a message a person sent from trail. */
export type DiscussedData = {
	readonly pull: string;
	readonly title: string;
	readonly url?: string;
	readonly about: string;
	readonly material: string;
	readonly text: string;
	/** Names a question asked beside the code, which shows the answer there. */
	readonly ask?: string;
};

export const Discussed = trailPlugin.entry<DiscussedData>("discussed");
