import type { Context } from "@earendil-works/pi-roam/v1";
import type { Action } from "@earendil-works/pi-roam/v1/web";
import type { ListAnswers, ListParts } from "./list-messages.ts";
import { type Linked, PageClient } from "./page-client.ts";

export type KnownList = Linked & Partial<ListParts>;

/** A person's pull requests and settings as trail tells them, and what the page changes in them. */
export class ListClient extends PageClient<ListParts, ListAnswers, KnownList> {
	constructor(address: (ctx: Context) => Promise<{ readonly url: string }>, run: Action["overlap"]) {
		super({ link: "connecting" }, address, run);
	}
}
