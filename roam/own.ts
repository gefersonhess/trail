import { arr, bool, method, obj, opt, PersonId, Server, SessionId, type Static, str } from "@earendil-works/pi-roam/v1";
import { trailPlugin } from "./plugin.ts";

export const TrailApp = trailPlugin.app("app");

/** A browser tab's own name for its screen, kept over a reload. It picks among one person's screens only. */
export const TabId = str({ pattern: "^[a-z0-9-]{1,64}$" });

/** Where a screen is shown: in that tab, and beside a session's chat or as the app of its own. */
export const ScreenPlace = obj({ tab: TabId, session: opt(SessionId) });

const Host = obj({ host: str(), saved: bool() });
export type Host = Static<typeof Host>;

/** What a signed-in person may do with trail: open a screen of their own, and keep their GitHub tokens. */
export const MyTrail = trailPlugin.remote("mine", {
	version: 1,
	params: {},
	hostAddress: () => Server(),
	admission: obj({ person: PersonId }),
	state: {
		hosts: arr(Host),
		/** The sessions whose agent they sent code to from trail. */
		discussedIn: arr(SessionId),
	},
	methods: {
		screen: method(ScreenPlace, obj({ url: str() })),
		saveToken: method(obj({ host: str(), token: str({ min: 1, max: 1000 }) })),
		removeToken: method(obj({ host: str() })),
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
};

export const Discussed = trailPlugin.entry<DiscussedData>("discussed");
