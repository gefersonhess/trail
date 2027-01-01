import { type ChildProcess, spawn } from "node:child_process";
import { createInterface } from "node:readline";
import type { Static } from "@earendil-works/pi-roam/v1";
import type { Pull } from "./chats.ts";
import type { DiscussionParts } from "./discussion-messages.ts";
import type { ListParts } from "./list-messages.ts";
import type { Suggest, Waiting as WaitingNow } from "./own.ts";
import type { ReviewCall, ReviewParts, ToReviewPage } from "./review-messages.ts";

const EXIT_USAGE = 2;
const STDERR_LINES = 5;
const STOP_TIMEOUT_MS = 5_000;

export type Token = { readonly host: string; readonly token: string };
export type Begin = {
	readonly person: string;
	readonly cols: number;
	readonly rows: number;
	readonly tokens: readonly Token[];
	/** They own the machine, and have what the `trail` in their terminal has. */
	readonly own?: true;
	/** The screen is beside a session's chat, so it may send `Discuss` lines. */
	readonly discuss?: true;
	/** The folder the session's agent works in, for a person who may write to it. */
	readonly folder?: string;
	/** The pull request whose own chat the screen is beside. */
	readonly pull?: Pull;
};
/** A review the page draws itself (docs/sessions.md): of a pull request, or of a folder the person may read. */
export type BeginReview = Pick<Begin, "person" | "tokens" | "own"> &
	({ readonly pull: Pull } | { readonly folder: string }) & {
		/** Its `Discuss` lines reach an agent. */
		readonly discuss: true;
	};
/** What a person said about a part of a review, for the agent of the session around the screen (docs/adr/0042). */
export type Discuss = {
	readonly id: number;
	readonly host: string;
	readonly repo: string;
	readonly number: number;
	/** The number is a discussion's. */
	readonly discussion?: true;
	readonly title: string;
	readonly url?: string;
	readonly head: string;
	readonly about: string;
	readonly material: string;
	readonly text: string;
	/** Names a question whose answer the page shows beside the code. */
	readonly ask?: string;
	/** They know that others can open the session. */
	readonly othersMayRead?: true;
	/** A checkout of the pull request: this is for its own chat, which opens, and hears `text` unless it is empty. */
	readonly folder?: string;
};
export type DiscussAnswer = {
	/** The chat it went to. */
	readonly session?: string;
	readonly othersCanRead?: boolean;
	readonly error?: string;
};
/** What a session's agent asks of the review on a screen (docs/adr/0043). */
export type Ask =
	| { readonly read: true; readonly othersCanRead: boolean }
	| { readonly diff: string; readonly othersCanRead: boolean }
	| { readonly suggest: Static<typeof Suggest> };
export type AskAnswer = { readonly id: string; readonly text?: string; readonly error?: string };
/** What needs a person, for their inbox (docs/adr/0043). */
export type Waiting = Static<typeof WaitingNow> & {
	/** Some came or changed in a way they asked to hear about. */
	readonly news?: true;
};
export type Line = {
	readonly waiting?: Waiting;
	readonly screen: string;
	readonly end?: true;
	readonly error?: string;
	readonly discuss?: Discuss;
	readonly answer?: AskAnswer;
	readonly parts?: Partial<ReviewParts & ListParts & DiscussionParts>;
	readonly result?: NonNullable<ToReviewPage["result"]>;
};

export type ProcessEvents = {
	/** One line of a screen, and the text it came as. */
	readonly onLine: (line: Line, text: string) => void;
	/** The process is gone, with every screen it ran. */
	readonly onEnd: (reason: string) => void;
};

/** One `trail sessions`: a line of JSON at a time in both directions (docs/adr/0041). */
export class TrailProcess {
	#ended = false;
	readonly #child: ChildProcess;
	readonly #events: ProcessEvents;
	readonly #exited: Promise<unknown>;
	#stderr: string[] = [];

	constructor(command: string, args: readonly string[], events: ProcessEvents) {
		this.#events = events;
		const child = spawn(command, args, { stdio: ["pipe", "pipe", "pipe"] });
		this.#child = child;
		child.on("error", (error: NodeJS.ErrnoException) =>
			this.#end(
				error.code === "ENOENT"
					? `${command} isn't on the PATH of the Pi Roam server.${command === "go" ? " Trail is built with it: install Go, then run pi-roam restart in a terminal that has it." : ""}`
					: `${command} didn't start: ${error.message}`,
			),
		);
		this.#exited = new Promise((resolve) => {
			child.once("close", (code, signal) => {
				const why = [`${command} stopped (${signal ?? `exit code ${code}`}).`];
				if (code === EXIT_USAGE)
					why.push(`It isn't the trail this plugin needs: update ${command}, or install the plugin from git.`);
				this.#end([...why, ...this.#stderr].join("\n"));
				resolve(undefined);
			});
		});
		// A write to a process that is gone fails here too; its "close" already says why.
		child.stdin.on("error", () => {});
		createInterface({ input: child.stdout }).on("line", (text) => this.#receive(text));
		createInterface({ input: child.stderr }).on("line", (line) => {
			this.#stderr = [...this.#stderr, line].slice(-STDERR_LINES);
		});
	}

	get ended(): boolean {
		return this.#ended;
	}

	start(screen: string, begin: Begin): void {
		this.#send({ screen, start: begin });
	}

	/** Tells what needs a person on `screen`, which shows nothing, until it ends. */
	follow(screen: string, begin: Pick<Begin, "person" | "tokens" | "own">): void {
		this.#send({ screen, follow: begin });
	}

	review(screen: string, begin: BeginReview): void {
		this.#send({ screen, review: begin });
	}

	/** Opens a GitHub discussion for a page that draws it. */
	discussion(screen: string, begin: BeginReview): void {
		this.#send({ screen, discussion: begin });
	}

	/** Tells the page a person's pull requests and settings (docs/sessions.md). */
	list(screen: string, begin: Pick<Begin, "person" | "tokens" | "own">): void {
		this.#send({ screen, list: begin });
	}

	call(screen: string, call: ReviewCall): void {
		this.#send({ screen, call });
	}

	send(screen: string, message: { readonly size?: readonly [number, number]; readonly input?: string }): void {
		this.#send({ screen, ...message });
	}

	answer(screen: string, id: number, answer: DiscussAnswer): void {
		this.#send({ screen, discussed: { id, ...answer } });
	}

	ask(screen: string, id: string, ask: Ask): void {
		this.#send({ screen, ask: { id, ...ask } });
	}

	endScreen(screen: string): void {
		this.#send({ screen, end: true });
	}

	async stop(): Promise<void> {
		if (this.#ended) return;
		this.#child.stdin?.end();
		const timer = setTimeout(() => this.#child.kill("SIGKILL"), STOP_TIMEOUT_MS);
		await this.#exited;
		clearTimeout(timer);
	}

	#send(message: object): void {
		if (!this.#ended) this.#child.stdin?.write(`${JSON.stringify(message)}\n`);
	}

	#receive(text: string): void {
		let line: Line;
		try {
			line = JSON.parse(text) as Line;
		} catch {
			this.#end(`trail said something that isn't JSON: ${text.slice(0, 200)}`);
			this.#child.kill("SIGKILL");
			return;
		}
		this.#events.onLine(line, text);
	}

	#end(reason: string): void {
		if (this.#ended) return;
		this.#ended = true;
		this.#events.onEnd(reason);
	}
}
