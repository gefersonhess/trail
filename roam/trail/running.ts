import { type Line, type SignIn, TrailProcess, type Waiting } from "./trail-process.ts";

/** How long after trail stopped by itself it starts again to follow people's pull requests. */
const FOLLOW_AGAIN_MS = 60_000;

export type Program = { readonly command: string; readonly args: readonly string[] };

export type RunningHost = {
	readonly program: () => Program;
	/** The people whose pull requests are followed when they have no page open too, with their tokens. */
	readonly followed: () => Promise<readonly SignIn[]>;
	readonly waiting: (person: string, waiting: Waiting) => void;
};

/** The one `trail sessions` of this Pi, started when something needs it and shared by everyone. */
export class Running {
	readonly #host: RunningHost;
	/** The person each line of the process that only follows is about. */
	readonly #following = new Map<string, string>();
	readonly #lent = new Map<string, (line: Line) => void>();
	#again: ReturnType<typeof setTimeout> | undefined;
	#process: TrailProcess | undefined;
	#closed = false;

	constructor(host: RunningHost) {
		this.#host = host;
	}

	/** Trail for what is named `id`. It hears the lines with that name once it gave `onLine`, the last of them an `end`. */
	lend(id: string, onLine?: (line: Line) => void): TrailProcess | undefined {
		if (onLine !== undefined) this.#lent.set(id, onLine);
		return this.#lent.has(id) ? this.#running() : undefined;
	}

	giveBack(id: string): void {
		if (this.#lent.delete(id) && this.#process?.ended === false) this.#process.endScreen(id);
	}

	/** Follows the pull requests of everyone with a token, with the tokens they have now. */
	async follow(): Promise<void> {
		clearTimeout(this.#again);
		const people = await this.#host.followed();
		for (const id of this.#following.keys()) this.#process?.endScreen(id);
		this.#following.clear();
		for (const signIn of people) {
			const id = crypto.randomUUID();
			this.#following.set(id, signIn.person);
			this.#running()?.follow(id, signIn);
		}
	}

	async close(): Promise<void> {
		this.#closed = true;
		clearTimeout(this.#again);
		await this.#process?.stop();
	}

	#running(): TrailProcess | undefined {
		if (this.#closed) return undefined;
		if (this.#process === undefined || this.#process.ended) {
			const { command, args } = this.#host.program();
			this.#process = new TrailProcess(command, args, {
				onLine: (line) => this.#receive(line),
				onEnd: (reason) => {
					for (const [id, onLine] of [...this.#lent]) onLine({ screen: id, end: true, error: reason });
					if (this.#following.size === 0 || this.#closed) return;
					this.#following.clear();
					this.#again = setTimeout(() => this.#followAgain(), FOLLOW_AGAIN_MS);
				},
			});
		}
		return this.#process;
	}

	#followAgain(): void {
		this.follow().catch((error: unknown) => console.error("gefersonhess.trail: nobody's inbox is followed", error));
	}

	#receive(line: Line): void {
		// Trail's last words come while it stops, when nothing here may be told any more.
		if (this.#closed) return;
		const followed = this.#following.get(line.screen);
		if (followed === undefined) this.#lent.get(line.screen)?.(line);
		else if (line.waiting !== undefined) this.#host.waiting(followed, line.waiting);
	}
}
