import { arr, bool, method, obj, PersonId, Server, type Static, str } from "@earendil-works/pi-roam/v1";
import { trailPlugin } from "./plugin.ts";

export const TrailApp = trailPlugin.app("app");

/** A browser tab's own name for its screen, kept over a reload. It picks among one person's screens only. */
export const TabId = str({ pattern: "^[a-z0-9-]{1,64}$" });

const Host = obj({ host: str(), saved: bool() });
export type Host = Static<typeof Host>;

/** What a signed-in person may do with trail: open a screen of their own, and keep their GitHub tokens. */
export const MyTrail = trailPlugin.remote("mine", {
	version: 1,
	params: {},
	hostAddress: () => Server(),
	admission: obj({ person: PersonId }),
	state: { hosts: arr(Host) },
	methods: {
		screen: method(obj({ tab: TabId }), obj({ url: str() })),
		saveToken: method(obj({ host: str(), token: str({ min: 1, max: 1000 }) })),
		removeToken: method(obj({ host: str() })),
	},
});
