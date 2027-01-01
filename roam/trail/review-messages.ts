import { bool, int, obj, opt, SessionId, type Static, str } from "@earendil-works/pi-roam/v1";

export const REVIEW_PATH = "review";

/** Trail ended it: it opens again only when the person asks. */
export const CLOSE_ENDED = 4000;
/** The same tab's page opened somewhere else, such as in a duplicated tab. */
export const CLOSE_MOVED = 4001;
/** The page sent something it never sends. */
export const CLOSE_REFUSED = 4002;

export const PullRequest = obj({
	host: str({ min: 1, max: 253 }),
	repo: str({ pattern: "^[A-Za-z0-9._-]{1,100}/[A-Za-z0-9._-]{1,100}$" }),
	number: int({ min: 1 }),
});
/** What a review is of: a pull request, or the changes in the folder a session's agent works in. */
export const ReviewTarget = obj({ pull: opt(PullRequest), session: opt(SessionId) });
export type ReviewTarget = Static<typeof ReviewTarget>;
/** What a page follows over its socket: a review, a discussion, or the person's list of pull requests and their settings. */
export const PageTarget = obj({
	pull: opt(PullRequest),
	session: opt(SessionId),
	discussion: opt(PullRequest),
	list: opt(bool()),
});
export type PageTarget = Static<typeof PageTarget>;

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

export type ThreadComment = {
	readonly id: number;
	readonly url: string;
	readonly author: string;
	readonly body: string;
	readonly at: string;
};
export type Thread = {
	readonly id: string;
	readonly path: string;
	/** Missing when its line is gone. */
	readonly line?: number;
	readonly resolved?: boolean;
	readonly outdated?: boolean;
	readonly comments: readonly ThreadComment[];
};
/** The pull request's threads on GitHub, and who the person is there. */
export type Threads = { readonly viewer: string; readonly threads: readonly Thread[] };

export type Kind = "blocking" | "question" | "nit" | "note";
export type Verdict = "comment" | "approve" | "request-changes" | "draft";
/** What a comment or a reply is written on. */
export type Written = {
	readonly path: string;
	readonly side: Side;
	readonly line: number;
	readonly endLine?: number;
	/** The thread a reply answers. */
	readonly thread?: string;
	readonly kind: Kind;
	readonly body: string;
	/** Not part of the next send. */
	readonly leftOut?: boolean;
};
export type Draft = Written & {
	readonly id: string;
	/** Its line's text is gone. */
	readonly adrift?: boolean;
};
export type Commit = {
	readonly id: string;
	readonly short: string;
	readonly subject: string;
	readonly author: string;
	readonly date: string;
	readonly merge?: boolean;
};
/** The commits of the whole change, oldest first. */
export type Commits = {
	readonly commits: readonly Commit[];
	/** How many came after the person's last review. */
	readonly since?: number;
	/** The ones on screen, when it isn't all of them. */
	readonly run?: { readonly first: string; readonly last: string };
};

/** What the person wrote and didn't send yet. */
export type Drafts = {
	readonly drafts: readonly Draft[];
	readonly verdict: Verdict;
	readonly body: string;
	readonly sending: boolean;
	/** A review went out at the commit on screen. */
	readonly reviewed: boolean;
};

/** What the person wrote on a line for themselves. */
export type Note = Omit<Written, "thread" | "kind" | "leftOut"> & {
	readonly id: string;
	/** Its line's text is gone. */
	readonly gone?: boolean;
};

/** What the agent thinks is worth a look. It is a comment only once the person makes it one. */
export type Finding = {
	readonly id: string;
	readonly path: string;
	readonly line?: number;
	readonly endLine?: number;
	/** The thread it would reply to. */
	readonly thread?: string;
	readonly kind: Kind;
	readonly text: string;
	/** What the agent did to be sure. */
	readonly checked?: string;
	readonly state?: "kept" | "dismissed";
};
export type AskKind = "review" | "note" | "fix" | "comments" | "draw";
/** Something the person asked the agent, in the review's chat. */
export type Asked = {
	readonly id: string;
	/** Missing for a question. */
	readonly kind?: AskKind;
	readonly path?: string;
	readonly side?: Side;
	readonly line?: number;
	readonly endLine?: number;
	readonly thread?: string;
	readonly question: string;
	/** Missing until the page found it in the chat. */
	readonly answer?: string;
	readonly failed?: boolean;
	/** They went on with it in the chat. */
	readonly deeper?: boolean;
};
export type Ai = {
	/** Why no agent gets this code. */
	readonly blocked?: string;
	/** The person can change that. */
	readonly canAllow?: boolean;
	readonly overview?: string;
	/** The agent wrote about a commit before the one on screen. */
	readonly older?: boolean;
	readonly findings: readonly Finding[];
	readonly asked: readonly Asked[];
	/** What happened since a last visit that was long ago. */
	readonly missed?: {
		readonly since: string;
		readonly commits: readonly string[];
		readonly comments: readonly string[];
	};
};

/** A public declaration or a dependency that the change adds, removes or changes. */
export type Changed = {
	readonly change: "added" | "removed" | "changed";
	readonly subject: string;
	readonly detail?: string;
	readonly before?: string;
	readonly breaking?: boolean;
	readonly path: string;
	/** Missing for a dependency. One that is removed has its line in the base. */
	readonly line?: number;
};
export type Facts = {
	/** The ones that failed. */
	readonly checks: readonly { readonly name: string; readonly url?: string }[];
	/** Why the pull request is in the list. */
	readonly reason?: string;
	/** What the person wrote on why they review it. */
	readonly why?: string;
	/** The names of changed functions that no test reaches. */
	readonly untested: readonly string[];
	/** What was pushed since the last review changed nothing. */
	readonly quiet?: boolean;
	readonly api: readonly Changed[];
	readonly dependencies: readonly Changed[];
};

/** The parts of a review, each sent whole when it changes. */
export type ReviewParts = {
	readonly about: About;
	readonly outline: Outline;
	readonly marks: Marks;
	readonly commits: Commits;
	readonly threads: Threads;
	readonly drafts: Drafts;
	readonly notes: readonly Note[];
	readonly facts: Facts;
	readonly ai: Ai;
	readonly settings: Settings;
};

export type Layout = "unified" | "side-by-side";
/** What the person set for every review. */
export type Settings = {
	readonly layout: Layout;
	/** A colour behind changed lines. */
	readonly tint: boolean;
	readonly seenOnScroll: boolean;
	/** What goes along with every review they ask the agent for. */
	readonly instructions: string;
	/** Patterns of the files left out of reviews; the others say which pull requests are left out of the list. */
	readonly files: readonly string[];
	readonly titles: readonly string[];
	readonly labels: readonly string[];
	readonly authors: readonly string[];
};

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
/** Where a name is declared. One in a library says what its file is called, and has all of it when trail reads it. */
export type PlaceOfName = {
	readonly path: string;
	readonly side: Side;
	readonly line: number;
	readonly at: number;
	readonly library?: true;
	readonly text?: readonly string[];
};
export type CallSpot = {
	readonly from: string;
	readonly to: string;
	readonly line: number;
	readonly at: number;
	readonly end: number;
};
/** What was said went to the chat of a session, or to none, since others can read it. */
export type InChat = { readonly session?: string; readonly othersCanRead?: boolean };
/** Each question's answer. */
export type Answers = {
	readonly lines: { readonly review: string; readonly engine: string; readonly lines: readonly CodeLine[] };
	readonly names: {
		readonly review: string;
		readonly names: Readonly<Record<string, NameSpot>>;
		readonly calls: readonly CallSpot[];
	};
	readonly hover: { readonly text: string };
	readonly definition: { readonly places: readonly PlaceOfName[] };
	readonly seen: object;
	readonly place: object;
	readonly scope: object;
	readonly commits: object;
	readonly refresh: object;
	readonly draft: { readonly id: string };
	readonly undraft: object;
	readonly why: object;
	readonly note: object;
	readonly image: { readonly format: "png" | "jpeg" | "gif"; readonly data: string };
	readonly summary: object;
	readonly send: { readonly url: string; readonly sent: number };
	readonly post: object;
	readonly resolve: object;
	readonly markdown: { readonly text: string };
	readonly question: InChat;
	readonly chat: InChat;
	readonly answered: object;
	readonly deeper: object;
	readonly forget: object;
	readonly finding: object;
	readonly settings: object;
	readonly allow: object;
};

export type ToPage<Parts> = {
	readonly parts?: Partial<Parts>;
	readonly result?: { readonly id: number; readonly value?: unknown; readonly error?: string };
	readonly end?: true;
	readonly error?: string;
};
export type ToReviewPage = ToPage<ReviewParts>;
