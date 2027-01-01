import { checkValue, type SessionId } from "@earendil-works/pi-roam/v1";
import type { WebSocketHandle } from "@earendil-works/pi-roam/v1/server";
import type { ChatPlace } from "./chats.ts";
import {
	type About,
	CLOSE_ENDED,
	CLOSE_MOVED,
	CLOSE_REFUSED,
	type FromReviewPage,
	PageTarget,
	type ReviewTarget,
	type ToReviewPage,
} from "./review-messages.ts";
import type { Running } from "./running.ts";
import type { Ask, AskAnswer, Discuss, DiscussAnswer, Line, SignIn } from "./trail-process.ts";

/** How long a review stays open without a page: over a reload, or while the person reads something else. */
const DETACHED_MS = 10 * 60 * 1000;
/** Past this many reviews of one person, the one opened first ends. */
const MAX_REVIEWS = 8;
const MAX_BACKLOG = 32 * 1024 * 1024;
const MAX_METHOD = 40;
/** How long an agent waits for a review's answer, such as a file whose diff takes long. */
const ASK_MS = 60_000;

type WithoutOthers<A> = A extends { readonly suggest: unknown } ? A : Omit<A, "othersCanRead">;
export type AgentAsk = WithoutOthers<Ask>;

export type ReviewsHost<Ctx> = {
	readonly chat: (said: Discuss, folder: string, ctx: Ctx) => Promise<ChatPlace>;
	readonly discuss: (session: SessionId, said: Discuss, requestId: string, ctx: Ctx) => Promise<DiscussAnswer>;
	readonly othersRead: (session: SessionId, person: string) => Promise<boolean>;
	readonly chatOf: (person: string, pull: NonNullable<ReviewTarget["pull"]>) => Promise<SessionId | undefined>;
	readonly trail: Pick<Running, "lend" | "giveBack">;
	readonly signInOf: (person: string, ctx: Ctx) => Promise<Omit<SignIn, "person">>;
	readonly folderOf: (session: SessionId, ctx: Ctx) => Promise<string | undefined>;
};

type Review<Ctx> = {
	/** Its name to `trail sessions`: never the page's. */
	readonly id: string;
	readonly key: string;
	readonly person: string;
	readonly target: PageTarget;
	/** The call its page is on, as the person. */
	ctx: Ctx;
	/** When its page last said something. */
	used: number;
	/** Each part as it was last told, for a page that comes back. */
	readonly parts: Map<string, unknown>;
	socket: WebSocketHandle | undefined;
	timer?: ReturnType<typeof setTimeout>;
};

/** Every person's open reviews and lists of pull requests, each found by who Roam says is asking, what it is of and the tab it is in. */
export class Reviews<Ctx> {
	readonly #host: ReviewsHost<Ctx>;
	readonly #open = new Map<string, Review<Ctx>>();
	readonly #asked = new Map<string, (answer: AskAnswer) => void>();

	constructor(host: ReviewsHost<Ctx>) {
		this.#host = host;
	}

	/** Shows `person`'s review of `target` on `socket`, opening it when it isn't. */
	attach(socket: WebSocketHandle, person: string, tab: string, target: PageTarget, ctx: Ctx): void {
		const key = JSON.stringify([person, tab, target]);
		let review = this.#open.get(key);
		if (review !== undefined && hasFailed(review)) {
			this.#forget(review);
			review.socket?.close(CLOSE_MOVED, "moved");
			review = undefined;
		}
		if (review === undefined) {
			review = { id: crypto.randomUUID(), key, person, target, ctx, used: Date.now(), parts: new Map(), socket };
			this.#open.set(key, review);
			void this.#start(review);
		} else {
			clearTimeout(review.timer);
			const before = review.socket;
			review.socket = socket;
			review.ctx = ctx;
			review.used = Date.now();
			before?.close(CLOSE_MOVED, "moved");
			if (review.parts.size > 0) socket.send(JSON.stringify({ parts: Object.fromEntries(review.parts) }));
		}
		const { id } = review;
		socket.on("message", (data: unknown, binary: boolean) => {
			const message = binary ? undefined : read(String(data));
			if (message === undefined) socket.close(CLOSE_REFUSED, "refused");
			else if (review.socket === socket) {
				review.used = Date.now();
				this.#host.trail.lend(id)?.call(id, message.call);
			}
		});
		socket.once("close", () => {
			if (review.socket !== socket || this.#open.get(key) !== review) return;
			review.socket = undefined;
			review.timer = setTimeout(() => this.#end(review, {}), DETACHED_MS);
		});
	}

	/** Asks the review whose chat `session` is, the one used last, for its agent; undefined when none is open. */
	async ask(session: SessionId, ask: AgentAsk): Promise<AskAnswer | undefined> {
		const open = [...this.#open.values()].filter(isReview).sort((a, b) => b.used - a.used);
		const chats = await Promise.all(
			open.map(({ person, target: { pull, discussion = pull, session } }) =>
				discussion === undefined ? session : this.#host.chatOf(person, discussion),
			),
		);
		const review = open[chats.indexOf(session)];
		if (review === undefined) return undefined;
		const asked =
			"suggest" in ask ? ask : { ...ask, othersCanRead: await this.#host.othersRead(session, review.person) };
		const id = crypto.randomUUID();
		try {
			return await new Promise<AskAnswer>((resolve) => {
				const late = setTimeout(() => resolve({ id, error: "Trail took too long to answer. Try again." }), ASK_MS);
				this.#asked.set(id, (said) => {
					clearTimeout(late);
					resolve(said);
				});
				this.#host.trail.lend(review.id)?.ask(review.id, id, asked);
			});
		} finally {
			this.#asked.delete(id);
		}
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

	async #start(review: Review<Ctx>): Promise<void> {
		const { ctx, target } = review;
		const { pull, session } = target;
		const theirs = [...this.#open.values()].filter((one) => one.person === review.person && isReview(one));
		if (isReview(review) && theirs.length > MAX_REVIEWS) this.#end(theirs[0]!, {});
		try {
			const signIn = await this.#host.signInOf(review.person, ctx);
			if (target.list === true) {
				if (this.#open.get(review.key) === review)
					this.#host.trail
						.lend(review.id, (line) => this.#receive(review, line))
						?.list(review.id, { person: review.person, ...signIn });
				return;
			}
			if (target.discussion !== undefined) {
				if (this.#open.get(review.key) === review)
					this.#host.trail
						.lend(review.id, (line) => this.#receive(review, line))
						?.discussion(review.id, {
							person: review.person,
							...signIn,
							discuss: true,
							pull: target.discussion,
						});
				return;
			}
			const folder = session === undefined ? undefined : await this.#host.folderOf(session, ctx);
			if (this.#open.get(review.key) !== review) return;
			if (pull === undefined && folder === undefined) {
				this.#end(review, { error: "This session's agent has no folder on this machine that you may write to." });
				return;
			}
			this.#host.trail
				.lend(review.id, (line) => this.#receive(review, line))
				?.review(review.id, {
					person: review.person,
					...signIn,
					discuss: true,
					...(pull === undefined ? { folder: folder! } : { pull }),
				});
		} catch (error) {
			this.#end(review, { error: `Trail can't open this now: ${(error as Error).message}` });
		}
	}

	/** Says something in the review's chat as the person, and tells trail where it went. */
	async #discuss({ id, target, ctx }: Review<Ctx>, said: Discuss): Promise<void> {
		let answer: DiscussAnswer;
		try {
			const session =
				said.folder === undefined ? target.session : (await this.#host.chat(said, said.folder, ctx)).session;
			if (session === undefined) throw new Error("This review has no chat.");
			const sent = said.text === "" ? {} : await this.#host.discuss(session, said, `${id}:${said.id}`, ctx);
			answer = { ...sent, session };
		} catch (error) {
			answer = { error: (error as Error).message };
		}
		this.#host.trail.lend(id)?.answer(id, said.id, answer);
	}

	#receive(review: Review<Ctx>, { parts, result, answer, discuss, end, error }: Line): void {
		if (answer !== undefined) this.#asked.get(answer.id)?.(answer);
		if (discuss !== undefined) void this.#discuss(review, discuss);
		if (answer !== undefined || discuss !== undefined) return;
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

	#end(review: Review<Ctx>, last: Pick<ToReviewPage, "error">): void {
		this.#forget(review);
		review.socket?.send(JSON.stringify({ end: true, ...last } satisfies ToReviewPage));
		review.socket?.close(CLOSE_ENDED, "ended");
	}

	#forget(review: Review<Ctx>): void {
		clearTimeout(review.timer);
		if (this.#open.get(review.key) === review) this.#open.delete(review.key);
		this.#host.trail.giveBack(review.id);
	}
}

/** A review that never opened is opened anew for a page that comes back: its cause may be gone. */
const hasFailed = ({ parts }: Pick<Review<unknown>, "parts">) =>
	(parts.get("about") as About | undefined)?.status === "failed" && !parts.has("outline");

const isReview = ({ target }: Pick<Review<unknown>, "target">) => target.list !== true;

/** What a page follows, as its address says it. */
export function targetOf(text: string): PageTarget | undefined {
	try {
		const target: unknown = JSON.parse(Buffer.from(text, "base64url").toString());
		if (checkValue(PageTarget, target) !== undefined) return undefined;
		const { pull, session, discussion, list } = target as PageTarget;
		return [pull, session, discussion, list].filter((one) => one !== undefined).length === 1
			? (target as PageTarget)
			: undefined;
	} catch {
		return undefined;
	}
}

export const addressOf = (target: PageTarget) => Buffer.from(JSON.stringify(target)).toString("base64url");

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
