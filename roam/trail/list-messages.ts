import type { Settings, ToPage } from "./review-messages.ts";

export type ListSection = "waiting" | "requested" | "yours" | "watching" | "done";
export type ListPull = {
	readonly host: string;
	readonly repo: string;
	readonly number: number;
	readonly discussion?: boolean;
	readonly title: string;
	readonly author: string;
	readonly url: string;
	readonly body?: string;
	readonly section: ListSection;
	/** What happened, in a word or two. */
	readonly event?: string;
	readonly tone: "urgent" | "new" | "bad" | "quiet";
	/** What happened, in a sentence. */
	readonly reason?: string;
	readonly draft?: boolean;
	readonly muted?: boolean;
	readonly checks?: string;
	/** The checks that failed. */
	readonly failing?: readonly string[];
	/** The commits since the person's last review. */
	readonly commits?: readonly string[];
	/** Who answered them, and where. */
	readonly answers?: readonly { readonly by: string; readonly path: string; readonly line?: number }[];
	readonly updated: string;
	readonly size?: {
		readonly paths: number;
		readonly changes: number;
		readonly untested: number;
		/** The pull request changed since it was measured. */
		readonly older?: boolean;
	};
	readonly sizing?: boolean;
};
export type Alert = "requests" | "replies" | "pushes";
export type ListRepo = {
	readonly name: string;
	readonly watch: "all" | "involved";
	readonly notify: readonly Alert[];
	readonly drafts: boolean;
	readonly discussions: boolean;
};
export type ListHost = {
	readonly name: string;
	readonly ai: boolean;
	/** They follow something on it, or set something for it. */
	readonly listed: boolean;
	readonly polled?: string;
	readonly error?: string;
	readonly repos: readonly ListRepo[];
};
export type ListParts = {
	readonly list: { readonly problem?: string; readonly pulls: readonly ListPull[] };
	readonly hosts: readonly ListHost[];
	readonly settings: Settings;
};
export type ListAnswers = Readonly<
	Record<"done" | "mute" | "size" | "settings" | "host" | "forgetHost" | "follow" | "unfollow" | "repo", object>
>;
export type ToListPage = ToPage<ListParts>;
