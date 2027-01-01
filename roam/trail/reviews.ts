import { checkValue, type SessionId } from "@earendil-works/pi-roam/v1";
import type { WebSocketHandle } from "@earendil-works/pi-roam/v1/server";
import { type About, type FromReviewPage, ReviewTarget, type ToReviewPage } from "./review-messages.ts";
import { CLOSE_ENDED, CLOSE_MOVED, CLOSE_REFUSED } from "./screen-messages.ts";
import type { Screens, SignIn } from "./screens.ts";
import type { Line } from "./trail-process.ts";

/** How long a review stays open without a page: over a reload, or while the person reads something else. */
const DETACHED_MS = 10 * 60 * 1000;
/** Past this many reviews of one person, the one opened first ends. */
const MAX_REVIEWS = 8;
const MAX_BACKLOG = 32 * 1024 * 1024;
const MAX_METHOD = 40;

export type ReviewsHost<Ctx> = {
	readonly screens: Pick<Screens<Ctx>, "lend" | "giveBack">;
	readonly signInOf: (person: string, ctx: Ctx) => Promise<SignIn>;
	readonly folderOf: (session: SessionId, ctx: Ctx) => Promise<string | undefined>;
};

type Review = {
	/** Its name to `trail sessions`: never the page's. */
	readonly id: string;
	readonly key: string;
	readonly person: string;
	/** Each part as it was last told, for a page that comes back. */
	readonly parts: Map<string, unknown>;
	socket: WebSocketHandle | undefined;
	timer?: ReturnType<typeof setTimeout>;
};

/** Every person's open reviews, each found by who Roam says is asking, what it is of and the tab it is in. */
export class Reviews<Ctx> {
	readonly #host: ReviewsHost<Ctx>;
	readonly #open = new Map<string, Review>();

	constructor(host: ReviewsHost<Ctx>) {
		this.#host = host;
	}

	/** Shows `person`'s review of `target` on `socket`, opening it when it isn't. */
	attach(socket: WebSocketHandle, person: string, tab: string, target: ReviewTarget, ctx: Ctx): void {
		const key = JSON.stringify([person, tab, target.pull ?? target.session]);
		let review = this.#open.get(key);
		if (review !== undefined && hasFailed(review)) {
			this.#forget(review);
			review.socket?.close(CLOSE_MOVED, "moved");
			review = undefined;
		}
		if (review === undefined) {
			review = { id: crypto.randomUUID(), key, person, parts: new Map(), socket };
			this.#open.set(key, review);
			void this.#start(review, target, ctx);
		} else {
			clearTimeout(review.timer);
			const before = review.socket;
			review.socket = socket;
			before?.close(CLOSE_MOVED, "moved");
			if (review.parts.size > 0) socket.send(JSON.stringify({ parts: Object.fromEntries(review.parts) }));
		}
		const { id } = review;
		socket.on("message", (data: unknown, binary: boolean) => {
			const message = binary ? undefined : read(String(data));
			if (message === undefined) socket.close(CLOSE_REFUSED, "refused");
			else if (review.socket === socket) this.#host.screens.lend(id)?.call(id, message.call);
		});
		socket.once("close", () => {
			if (review.socket !== socket || this.#open.get(key) !== review) return;
			review.socket = undefined;
			review.timer = setTimeout(() => this.#end(review, {}), DETACHED_MS);
		});
	}

	/** Ends `person`'s reviews, so their pages open them again with the tokens they have now. */
	restart(person: string): void {
		for (const review of [...this.#open.values()]) {
			if (review.person !== person) continue;
			this.#forget(review);
			review.socket?.close(1012, "restart");
		}
	}

	close(): void {
		for (const review of this.#open.values()) clearTimeout(review.timer);
	}

	async #start(review: Review, { pull, session }: ReviewTarget, ctx: Ctx): Promise<void> {
		const theirs = [...this.#open.values()].filter(({ person }) => person === review.person);
		if (theirs.length > MAX_REVIEWS) this.#end(theirs[0]!, {});
		try {
			const signIn = await this.#host.signInOf(review.person, ctx);
			const folder = session === undefined ? undefined : await this.#host.folderOf(session, ctx);
			if (this.#open.get(review.key) !== review) return;
			if (pull === undefined && folder === undefined) {
				this.#end(review, { error: "This session's agent has no folder on this machine that you may write to." });
				return;
			}
			this.#host.screens
				.lend(review.id, (line) => this.#receive(review, line))
				?.review(review.id, {
					person: review.person,
					...signIn,
					...(pull === undefined ? { folder: folder! } : { pull }),
				});
		} catch (error) {
			this.#end(review, { error: `The review can't be opened now: ${(error as Error).message}` });
		}
	}

	#receive(review: Review, { parts, result, end, error }: Line): void {
		if (end === true) {
			this.#end(review, error === undefined ? {} : { error });
			return;
		}
		for (const [name, part] of Object.entries(parts ?? {})) review.parts.set(name, part);
		const { socket } = review;
		if (socket === undefined || socket.readyState !== socket.OPEN) return;
		if (socket.bufferedAmount > MAX_BACKLOG) {
			socket.terminate();
			return;
		}
		const message: ToReviewPage = {
			...(parts === undefined ? {} : { parts }),
			...(result === undefined ? {} : { result }),
		};
		socket.send(JSON.stringify(message));
	}

	#end(review: Review, last: Pick<ToReviewPage, "error">): void {
		this.#forget(review);
		review.socket?.send(JSON.stringify({ end: true, ...last } satisfies ToReviewPage));
		review.socket?.close(CLOSE_ENDED, "ended");
	}

	#forget(review: Review): void {
		clearTimeout(review.timer);
		if (this.#open.get(review.key) === review) this.#open.delete(review.key);
		this.#host.screens.giveBack(review.id);
	}
}

/** A review that never opened is opened anew for a page that comes back: its cause may be gone. */
const hasFailed = ({ parts }: Review) =>
	(parts.get("about") as About | undefined)?.status === "failed" && !parts.has("outline");

/** What a review is of, as its address says it. */
export function targetOf(text: string): ReviewTarget | undefined {
	try {
		const target: unknown = JSON.parse(Buffer.from(text, "base64url").toString());
		if (checkValue(ReviewTarget, target) !== undefined) return undefined;
		const { pull, session } = target as ReviewTarget;
		return (pull === undefined) === (session === undefined) ? undefined : (target as ReviewTarget);
	} catch {
		return undefined;
	}
}

export const addressOf = (target: ReviewTarget) => Buffer.from(JSON.stringify(target)).toString("base64url");

function read(text: string): FromReviewPage | undefined {
	try {
		const { call } = JSON.parse(text) as Partial<FromReviewPage>;
		const { id, method, params } = call ?? {};
		const good =
			Number.isSafeInteger(id) &&
			typeof method === "string" &&
			method.length <= MAX_METHOD &&
			typeof params === "object" &&
			params !== null;
		return good ? { call: { id: id!, method, params } } : undefined;
	} catch {
		return undefined;
	}
}
