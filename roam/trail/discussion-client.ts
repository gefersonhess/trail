import type { Context, SessionId } from "@earendil-works/pi-roam/v1";
import type { Action } from "@earendil-works/pi-roam/v1/web";
import type { DiscussionAnswers, DiscussionParts } from "./discussion-messages.ts";
import { type Linked, PageClient } from "./page-client.ts";
import type { InChat } from "./review-messages.ts";

type Known = Linked &
	Partial<DiscussionParts> & {
		/** The session of the discussion's chat, once it was opened. */
		readonly chat?: SessionId;
	};

/** One GitHub discussion as trail tells it, and what the page does in it. */
export class DiscussionClient extends PageClient<DiscussionParts, DiscussionAnswers, Known> {
	/** What was typed in a box that was closed, by what it is on. */
	readonly typed = new Map<string, string>();

	constructor(address: (ctx: Context) => Promise<{ readonly url: string }>, run: Action["overlap"]) {
		super({ link: "connecting" }, address, run);
	}

	/** Asks the agent in the discussion's chat, or only opens the chat. */
	async say(method: "question" | "chat", params: object): Promise<InChat> {
		const answer = await this.ask(method, params);
		if (answer.session !== undefined) this.set({ chat: answer.session as SessionId });
		return answer;
	}
}
