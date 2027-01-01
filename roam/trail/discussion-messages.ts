import type { InChat, ToPage } from "./review-messages.ts";

export type DiscussionComment = {
	readonly id: string;
	readonly url: string;
	readonly author: string;
	readonly body: string;
	readonly at: string;
	readonly edited?: boolean;
	/** GitHub folds it away, as spam or off topic. */
	readonly hidden?: boolean;
	readonly deleted?: boolean;
};
/** A top-level comment and its replies. */
export type DiscussionThread = {
	readonly id: string;
	/** How many comments of others the person hasn't seen. */
	readonly unread: number;
	readonly answer?: boolean;
	/** GitHub lets the person choose it as the answer, or take that back. */
	readonly canAnswer?: boolean;
	readonly comments: readonly DiscussionComment[];
};
export type DiscussionDraft = {
	readonly id: string;
	/** Missing for a comment that starts a thread. */
	readonly thread?: string;
	readonly body: string;
	/** The agent wrote it: it goes out only once the person edits or keeps it. */
	readonly suggested?: boolean;
};
export type GitHubDiscussion = {
	/** Why it can't be read now. */
	readonly problem?: string;
	/** False until GitHub answered. */
	readonly read: boolean;
	readonly title: string;
	readonly url: string;
	readonly author: string;
	readonly body: string;
	readonly at: string;
	readonly category: string;
	readonly labels?: readonly string[];
	readonly closed?: boolean;
	readonly locked?: boolean;
	readonly viewer: string;
	readonly threads: readonly DiscussionThread[];
	readonly drafts: readonly DiscussionDraft[];
	readonly sending: boolean;
	readonly ai: { readonly blocked?: string; readonly canAllow?: boolean };
};

export type DiscussionParts = { readonly discussion: GitHubDiscussion };
/** Each question's answer (docs/sessions.md). */
export type DiscussionAnswers = {
	readonly draft: { readonly id: string };
	readonly undraft: object;
	readonly send: { readonly sent: number };
	readonly post: { readonly sent: number };
	readonly read: object;
	readonly answer: object;
	readonly question: InChat;
	readonly chat: InChat;
	readonly allow: object;
	readonly refresh: object;
};
export type ToDiscussionPage = ToPage<DiscussionParts>;
