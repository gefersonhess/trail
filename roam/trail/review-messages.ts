import { int, obj, opt, SessionId, type Static, str } from "@earendil-works/pi-roam/v1";

export const REVIEW_PATH = "review";

export const PullRequest = obj({
	host: str({ min: 1, max: 253 }),
	repo: str({ pattern: "^[A-Za-z0-9._-]{1,100}/[A-Za-z0-9._-]{1,100}$" }),
	number: int({ min: 1 }),
});
/** What a review is of: a pull request, or the changes in the folder a session's agent works in. */
export const ReviewTarget = obj({ pull: opt(PullRequest), session: opt(SessionId) });
export type ReviewTarget = Static<typeof ReviewTarget>;

/** A question of the page's, in the words of docs/sessions.md. */
export type ReviewCall = { readonly id: number; readonly method: string; readonly params: object };
export type FromReviewPage = { readonly call: ReviewCall };

export type FileStatus = "added" | "modified" | "deleted" | "renamed" | "copied";
export type NodeStatus = "added" | "changed" | "deleted" | "context";
export type Since = "new" | "changed" | "unchanged";
export type Side = "head" | "base";
export type Group = "tests" | "unpathed" | "unbuilt";
type Span = { readonly start: number; readonly count: number };
type Lines = readonly [first: number, last: number];

export type About = {
	readonly title: string;
	readonly pull?: {
		readonly host: string;
		readonly repo: string;
		readonly number: number;
		readonly url?: string;
		readonly author?: string;
		readonly base?: string;
		readonly head?: string;
		readonly body?: string;
		readonly checks?: string;
		/** What GitHub calls it; missing until GitHub answered. */
		readonly state?: "OPEN" | "CLOSED" | "MERGED";
	};
	readonly folder?: {
		readonly path: string;
		readonly branch?: string;
		readonly trunk?: string;
		readonly scope: "uncommitted" | "branch";
	};
	readonly status: "opening" | "loading" | "walking" | "ready" | "failed";
	readonly error?: string;
	readonly done: number;
	readonly total: number;
	readonly newer: boolean;
	readonly problems: readonly string[];
};
export type ReviewFile = {
	readonly path: string;
	readonly oldPath?: string;
	readonly status: FileStatus;
	readonly binary?: boolean;
	readonly hunks: readonly string[];
	readonly since?: Since;
};
export type ReviewNode = {
	readonly short: string;
	readonly file: string;
	readonly kind: string;
	readonly status: NodeStatus;
	readonly lines: Lines;
	readonly baseLines?: Lines;
	readonly hunks: readonly string[];
	readonly condition?: string;
	readonly since?: Since;
};
export type TreeRow = {
	readonly kind: "node" | "group" | "chain";
	readonly at: number;
	readonly node: string;
	readonly depth: number;
	readonly join?: boolean;
	readonly type?: boolean;
	readonly count?: number;
	readonly chain?: readonly string[];
};
export type ReviewPath = {
	readonly id: string;
	readonly name: string;
	readonly rows: readonly TreeRow[];
	readonly tests: readonly { readonly test: string; readonly calls: string; readonly lines: readonly number[] }[];
	readonly untested: readonly string[];
	readonly truncated?: boolean;
};
/** A change in the order of the numbers: a function on a path (`path` and `row`), or a file on none (`group`). */
export type Stop = {
	readonly path: number;
	readonly row: number;
	readonly node?: string;
	readonly file: string;
	readonly group?: Group;
};
/** A function that calls another, and the lines it does so on. */
export type Site = { readonly path: number; readonly node: string; readonly lines: readonly number[] };
export type Outline = {
	readonly review: string;
	readonly commits: { readonly base: string; readonly head: string; readonly mergeBase: string };
	readonly files: readonly ReviewFile[];
	readonly hunks: Readonly<Record<string, { readonly old: Span; readonly new: Span }>>;
	readonly nodes: Readonly<Record<string, ReviewNode>>;
	readonly paths: readonly ReviewPath[];
	readonly groups: Readonly<Partial<Record<Group, readonly string[]>>>;
	readonly hidden: readonly string[];
	readonly stops: readonly Stop[];
	readonly callers: Readonly<Record<string, readonly Site[]>>;
};
export type Place = {
	readonly node?: string;
	readonly file?: string;
	readonly side?: Side;
	readonly line?: number;
};
export type Marks = { readonly seen: readonly string[]; readonly place?: Place };

/** The parts of a review, each sent whole when it changes. */
export type ReviewParts = { readonly about: About; readonly outline: Outline; readonly marks: Marks };

/** A line of a file's diff. Its names are short since a file has thousands. */
export type CodeLine = {
	readonly k: "same" | "add" | "del";
	readonly o?: number;
	readonly n?: number;
	readonly t: string;
	/** The pair it stands in side by side. */
	readonly r: number;
	readonly c?: true;
	readonly s?: readonly (readonly [from: number, to: number])[];
};
export type NameSpot = { readonly side: Side; readonly line: number; readonly at: number; readonly end: number };
export type CallSpot = {
	readonly from: string;
	readonly to: string;
	readonly line: number;
	readonly at: number;
	readonly end: number;
};
/** Each question's answer. */
export type Answers = {
	readonly lines: { readonly review: string; readonly engine: string; readonly lines: readonly CodeLine[] };
	readonly names: {
		readonly review: string;
		readonly names: Readonly<Record<string, NameSpot>>;
		readonly calls: readonly CallSpot[];
	};
	readonly seen: object;
	readonly place: object;
	readonly scope: object;
	readonly refresh: object;
};

export type ToReviewPage = {
	readonly parts?: Partial<ReviewParts>;
	readonly result?: { readonly id: number; readonly value?: unknown; readonly error?: string };
	readonly end?: true;
	readonly error?: string;
};
