import {
	BACKGROUND_CONTEXT,
	type Context,
	type Host,
	type PersonId,
	type PiRoamPrincipal,
	type RequestId,
	until,
	withAbortSignal,
} from "@earendil-works/pi-roam/v1";
import { RequestOutcomeOf, raiseAsServer, Things } from "@earendil-works/pi-roam/v1/server";
import { KeptFile } from "./kept.ts";
import { ReviewsWaiting } from "./own.ts";
import { trailPlugin } from "./plugin.ts";
import type { Waiting } from "./trail-process.ts";

const MORNING_HOUR = 8;
/** The longest a timer can wait. */
const LONGEST_WAIT_MS = 2 ** 31 - 1;

type Row = {
	/** The inbox row they have now. */
	readonly request?: RequestId;
	/** They asked for no new row before then. */
	readonly quietUntil?: number;
};

/**
 * One row at a time in each person's Pi Roam inbox while pull requests need them (docs/adr/0043). A row that is open
 * counts up by itself; the next one comes with the next news after they closed it.
 */
export class Alerts {
	readonly #host: Pick<Host<PiRoamPrincipal>, "root">;
	readonly #kept: KeptFile<Record<string, Row>>;
	readonly #closing = new AbortController();
	readonly #context: Context = withAbortSignal(this.#closing.signal, BACKGROUND_CONTEXT);
	readonly #counts = new Map<string, number>();
	readonly #timers = new Map<string, ReturnType<typeof setTimeout>>();
	/** Each open row's closing, once what the person answered is kept. */
	readonly #followed = new Map<RequestId, Promise<void>>();
	#turn: Promise<void> = Promise.resolve();

	constructor(host: Pick<Host<PiRoamPrincipal>, "root">, file: string) {
		this.#host = host;
		this.#kept = new KeptFile(file);
	}

	told(person: string, { count, news }: Waiting): void {
		const first = !this.#counts.has(person);
		this.#counts.set(person, count);
		if (news === true) this.#inTurn(() => this.#raise(person));
		else if (first) this.#inTurn(() => this.#comeBack(person));
	}

	/** The person's row, while it is open. */
	async rowOf(person: string): Promise<RequestId | null> {
		const { request } = await this.#row(person);
		return request !== undefined && (await this.#open(request)) ? request : null;
	}

	close(): void {
		this.#closing.abort();
		for (const timer of this.#timers.values()) clearTimeout(timer);
	}

	#inTurn(work: () => Promise<void>): void {
		this.#turn = this.#turn.then(work).catch((error: unknown) => this.#failed("an inbox row wasn't raised", error));
	}

	#failed(what: string, error: unknown): void {
		const closed = this.#closing.signal.aborted || (error as { readonly code?: string }).code === "released";
		if (!closed) console.error(`gefersonhess.trail: ${what}`, error);
	}

	async #row(person: string): Promise<Row> {
		return (await this.#kept.read())[person] ?? {};
	}

	#open(request: RequestId): Promise<boolean> {
		return this.#host.root(async (root) => {
			const held = await root.get(RequestOutcomeOf, { request });
			try {
				return (await until(held.outcome, () => true, root)).kind === "open";
			} finally {
				held.release();
			}
		}, this.#context);
	}

	/** Picks up the row and the wait that a restart of Pi Roam left. */
	async #comeBack(person: string): Promise<void> {
		const { request, quietUntil } = await this.#row(person);
		if (request !== undefined) void this.#follow(person, request);
		else if (quietUntil !== undefined) this.#wake(person, quietUntil);
	}

	async #raise(person: string): Promise<void> {
		const { request, quietUntil = 0 } = await this.#row(person);
		const count = this.#counts.get(person) ?? 0;
		if (count === 0) return;
		if (Date.now() < quietUntil) {
			this.#wake(person, quietUntil);
			return;
		}
		if (request !== undefined) {
			if (await this.#open(request)) return;
			await this.#follow(person, request);
			return this.#raise(person);
		}
		const raised = await this.#host.root(async (root) => {
			const things = await root.get(Things, {});
			return raiseAsServer(
				things,
				ReviewsWaiting,
				{
					workspace: await things.pi({}, root),
					input: { count },
					why: "Trail follows your pull requests.",
					by: { kind: "plugin", plugin: trailPlugin.name },
					to: [person as PersonId],
					key: crypto.randomUUID(),
				},
				root,
			);
		}, this.#context);
		await this.#kept.change((kept) => ({ ...kept, [person]: { request: raised.request } }));
		void this.#follow(person, raised.request);
	}

	#follow(person: string, request: RequestId): Promise<void> {
		const following = this.#followed.get(request) ?? this.#closed(person, request);
		this.#followed.set(request, following);
		return following;
	}

	#closed(person: string, request: RequestId): Promise<void> {
		return this.#host
			.root(async (root) => {
				const held = await root.get(RequestOutcomeOf, { request });
				try {
					return await until(held.outcome, ({ kind }) => kind !== "open", root);
				} finally {
					held.release();
				}
			}, this.#context)
			.then(async (outcome) => {
				const later = outcome.kind === "resolved" && (outcome.result as { tomorrow?: boolean }).tomorrow === true;
				const quietUntil = later ? tomorrow() : undefined;
				await this.#kept.change((kept) => ({
					...kept,
					[person]: quietUntil === undefined ? {} : { quietUntil },
				}));
				if (quietUntil !== undefined) this.#wake(person, quietUntil);
			})
			.catch((error: unknown) => this.#failed("an inbox row can't be followed", error))
			.finally(() => this.#followed.delete(request));
	}

	#wake(person: string, at: number): void {
		clearTimeout(this.#timers.get(person));
		this.#timers.set(
			person,
			setTimeout(
				() => this.#inTurn(() => this.#raise(person)),
				Math.min(Math.max(at - Date.now(), 0), LONGEST_WAIT_MS),
			),
		);
	}
}

function tomorrow(): number {
	const morning = new Date();
	morning.setDate(morning.getDate() + 1);
	morning.setHours(MORNING_HOUR, 0, 0, 0);
	return morning.getTime();
}
