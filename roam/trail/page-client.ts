import type { Context } from "@earendil-works/pi-roam/v1";
import type { Action } from "@earendil-works/pi-roam/v1/web";
import { Connection } from "./connection.ts";
import type { FromReviewPage, ReviewCall, ToPage } from "./review-messages.ts";

export type Linked = {
	readonly link: "connecting" | "live" | "moved" | "ended";
	/** Why it ended. */
	readonly error?: string;
};

type Waiting = {
	readonly call: ReviewCall;
	readonly resolve: (value: unknown) => void;
	readonly reject: (error: Error) => void;
};

/** What trail tells a page part by part, and what the page asks of it (docs/sessions.md). */
export abstract class PageClient<Parts, Answers, Known extends Linked & Partial<Parts>> {
	#known: Known;
	readonly #connection: Connection<FromReviewPage, ToPage<Parts>>;
	readonly #heard = new Set<() => void>();
	readonly #waiting = new Map<number, Waiting>();
	/** A page that comes back may hear an answer meant for the one before. */
	#next = Math.floor(Math.random() * 2 ** 30);

	constructor(start: Known, address: (ctx: Context) => Promise<{ readonly url: string }>, run: Action["overlap"]) {
		this.#known = start;
		this.#connection = new Connection(address, run, {
			onOpen: () => {
				this.set({ link: "live" } as Partial<Known>);
				for (const { call } of this.#waiting.values()) this.#connection.send({ call });
			},
			onMessage: (message) => this.#receive(message),
			onMoved: () => this.set({ link: "moved" } as Partial<Known>),
			onLost: () => this.set({ link: "connecting" } as Partial<Known>),
		});
	}

	readonly subscribe = (heard: () => void): (() => void) => {
		this.#heard.add(heard);
		return () => void this.#heard.delete(heard);
	};
	readonly known = (): Known => this.#known;

	start(): void {
		this.#connection.start();
	}

	stop(): void {
		this.#connection.stop();
	}

	ask<M extends keyof Answers & string>(method: M, params: object): Promise<Answers[M]> {
		const call = { id: this.#next++, method, params };
		return new Promise<unknown>((resolve, reject) => {
			this.#waiting.set(call.id, { call, resolve, reject });
			this.#connection.send({ call });
		}) as Promise<Answers[M]>;
	}

	/** Takes over the parts that changed. */
	protected told(parts: Partial<Parts>): void {
		this.set(parts as unknown as Partial<Known>);
	}

	protected set(change: Partial<Known>): void {
		this.#known = { ...this.#known, ...change };
		for (const heard of this.#heard) heard();
	}

	#receive({ parts, result, end, error }: ToPage<Parts>): void {
		if (parts !== undefined) this.told(parts);
		if (result !== undefined) {
			const waiting = this.#waiting.get(result.id);
			this.#waiting.delete(result.id);
			if (result.error === undefined) waiting?.resolve(result.value);
			else waiting?.reject(new Error(result.error));
		}
		if (end === true) this.set({ link: "ended", ...(error === undefined ? {} : { error }) } as Partial<Known>);
	}
}
