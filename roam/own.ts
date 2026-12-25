import {
	arr,
	bool,
	int,
	method,
	nullable,
	obj,
	oneOf,
	opt,
	Server,
	type Static,
	str,
	tuple,
} from "@earendil-works/pi-roam/v1";
import { trailPlugin } from "./plugin.ts";

export const TrailApp = trailPlugin.app("app");

const ChangedFile = obj({
	path: str(),
	oldPath: opt(str()),
	status: oneOf("added", "modified", "deleted", "renamed", "copied"),
	binary: bool(),
});
export type ChangedFile = Static<typeof ChangedFile>;

const OpenedReview = obj({ review: str(), files: arr(ChangedFile) });
export type OpenedReview = Static<typeof OpenedReview>;

const LineChange = obj({ line: int(), spans: arr(tuple([int(), int()])) });
const FileDiff = obj({
	oldLines: arr(str()),
	newLines: arr(str()),
	rows: arr(tuple([nullable(int()), nullable(int())])),
	oldChanges: arr(LineChange),
	newChanges: arr(LineChange),
});
export type FileDiff = Static<typeof FileDiff>;

const methods = {
	open: method(obj({ repo: str(), base: str(), head: str() }), OpenedReview),
	fileDiff: method(obj({ review: str(), path: str() }), FileDiff),
};

export const TrailProcess = trailPlugin.local("process", { version: 1, params: {}, members: methods });

export const Reviewer = trailPlugin.remote("reviewer", {
	version: 1,
	params: {},
	hostAddress: () => Server(),
	admission: obj({}),
	state: {},
	methods,
});
