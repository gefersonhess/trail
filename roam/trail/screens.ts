import { checkValue, invalid, type SessionId } from "@earendil-works/pi-roam/v1";
import type { WebSocketHandle } from "@earendil-works/pi-roam/v1/server";
import type { ChatPlace, Pull } from "./chats.ts";
import { CLOSE_ENDED, CLOSE_MOVED, CLOSE_REFUSED, FromPage, type ToPage } from "./screen-messages.ts";
import {
	type Ask,
	type AskAnswer,
	type Begin,
	type Discuss,
	type DiscussAnswer,
	type Line,
	TrailProcess,
	type Waiting,
} from "./trail-process.ts";

/** How long a screen goes on without a page: over a reload, or while a phone sleeps. */
const DETACHED_MS = 10 * 60 * 1000;
/** Past this many screens of one person, the one opened first ends. */
const MAX_SCREENS = 8;
/** Output a socket may hold unsent: a page that reads none of it is cut off, and comes back to a whole screen. */
const MAX_BACKLOG = 8 * 1024 * 1024;
/** How long an agent waits for a review's answer, such as a file whose diff takes long. */
const ASK_MS = 60_000;
/** How long after trail stopped by itself it starts again to follow people's pull requests. */
const FOLLOW_AGAIN_MS = 60_000;

export type Program = { readonly command: string; readonly args: readonly string[] };

/** Where a page shows a screen: its tab's own name, and the session it is beside, if any. */
export type Place = { readonly tab: string; readonly session?: SessionId };

/** What a person's trail asks GitHub with. */
export type SignIn = Pick<Begin, "tokens" | "own">;

export type ScreensHost<Ctx> = {
	readonly program: () => Program;
	readonly signInOf: (person: string, ctx: Ctx) => Promise<SignIn>;
	readonly folderOf: (session: SessionId, ctx: Ctx) => Promise<string | undefined>;
	readonly othersRead: (session: SessionId, person: string, ctx: Ctx) => Promise<boolean>;
	readonly pullOf: (session: SessionId, person: string) => Promise<Pull | undefined>;
	readonly chat: (said: Discuss, folder: string, ctx: Ctx) => Promise<ChatPlace>;
	/** The people whose pull requests are followed when they have no screen too, with their tokens. */
	readonly followed: () => Promise<readonly (SignIn & { readonly person: string })[]>;
	readonly waiting: (person: string, waiting: Waiting) => void;
	readonly discuss: (session: SessionId, said: Discuss, requestId: string, ctx: Ctx) => Promise<DiscussAnswer>;
};

type WithoutOthers<A> = A extends { readonly suggest: unknown } ? A : Omit<A, "othersCanRead">;
export type AgentAsk = WithoutOthers<Ask>;

type Screen<Ctx> = {
	/** Its name to `trail sessions`: never the page's, so no page can name another person's. */
	readonly id: string;
	readonly key: string;
	readonly person: string;
	readonly session: SessionId | undefined;
	/** The pull request's chat its page showed last, whose agent may ask about the review too. */
	chat: SessionId | undefined;
	/** The call its page is on, as the person. */
	ctx: Ctx;
	socket: WebSocketHandle | undefined;
	/** When its page last said something. */
	used: number;
	timer?: ReturnType<typeof setTimeout>;
};

/** Every person's screens, each found by who Roam says is asking and the name their tab gave it. */
export class Screens<Ctx> {
	readonly #host: ScreensHost<Ctx>;
	readonly #byKey = new Map<string, Screen<Ctx>>();
	readonly #byId = new Map<string, Screen<Ctx>>();
	readonly #asked = new Map<string, (answer: AskAnswer) => void>();
	/** The person each line of the process that only follows is about. */
	readonly #following = new Map<string, string>();
	readonly #lent = new Map<string, (line: Line) => void>();
	#again: ReturnType<typeof setTimeout> | undefined;
	#process: TrailProcess | undefined;
	#closed = false;

	constructor(host: ScreensHost<Ctx>) {
		this.#host = host;
	}

	/** Shows `person`'s screen at `place` on `socket`, starting it when there is none. */
	attach(socket: WebSocketHandle, person: string, place: Place, ctx: Ctx): void {
		let shown: Promise<Screen<Ctx>> | undefined;
		socket.on("message", (data: unknown, binary: boolean) => {
			const message = binary ? undefined : read(String(data));
			if (message === undefined) {
				socket.close(CLOSE_REFUSED, "refused");
				return;
			}
			if (shown === undefined) {
				// A page says its size first: a screen without one would draw rows nobody can see.
				if (message.size !== undefined) shown = this.#show(socket, person, place, message.size, message.chat, ctx);
				return;
			}
			void shown.then((screen) => {
				screen.used = Date.now();
				if (screen.socket === socket) this.#process?.send(screen.id, message);
			});
		});
		socket.once("close", () => {
			void shown?.then((screen) => {
				if (screen.socket !== socket || this.#byId.get(screen.id) !== screen) return;
				screen.socket = undefined;
				screen.timer = setTimeout(() => this.#process?.endScreen(screen.id), DETACHED_MS);
			});
		});
	}

	/** Asks the review open beside `session`'s chat, in the screen used last, for its agent. */
	async ask(session: SessionId, ask: AgentAsk): Promise<string> {
		const screen = [...this.#byKey.values()]
			.filter((shown) => (shown.session === session || shown.chat === session) && shown.socket !== undefined)
			.sort((a, b) => b.used - a.used)[0];
		if (screen === undefined) {
			throw invalid(
				"args",
				"trail: nobody has Trail open beside this chat. Ask the person to open it from the + menu.",
			);
		}
		const asked: Ask =
			"suggest" in ask
				? ask
				: { ...ask, othersCanRead: await this.#host.othersRead(session, screen.person, screen.ctx) };
		const id = crypto.randomUUID();
		const answer = await new Promise<AskAnswer>((resolve) => {
			const late = setTimeout(() => resolve({ id, error: "Trail took too long to answer. Try again." }), ASK_MS);
			this.#asked.set(id, (said) => {
				clearTimeout(late);
				resolve(said);
			});
			this.#process?.ask(screen.id, id, asked);
		});
		this.#asked.delete(id);
		if (answer.error !== undefined) throw invalid("args", `trail: ${answer.error}`);
		return answer.text ?? "";
	}

	/**
	 * The one trail, for a part of the plugin that shows something else than a screen. It hears the lines named `id` once
	 * it gave `onLine`, the last of them an `end`.
	 */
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
		if (people.length === 0) return;
		const trail = this.#running();
		for (const followed of people) {
			const id = crypto.randomUUID();
			this.#following.set(id, followed.person);
			trail?.follow(id, followed);
		}
	}

	/** Ends `person`'s screens, so their pages start new ones with the tokens they have now. */
	restart(person: string): void {
		for (const screen of [...this.#byKey.values()]) {
			if (screen.person !== person) continue;
			this.#process?.endScreen(screen.id);
			this.#forget(screen);
			screen.socket?.close(1012, "restart");
		}
	}

	async close(): Promise<void> {
		this.#closed = true;
		clearTimeout(this.#again);
		for (const screen of this.#byKey.values()) clearTimeout(screen.timer);
		await this.#process?.stop();
	}

	async #show(
		socket: WebSocketHandle,
		person: string,
		{ tab, session }: Place,
		size: readonly [number, number],
		chat: SessionId | undefined,
		ctx: Ctx,
	): Promise<Screen<Ctx>> {
		const key = JSON.stringify([person, tab, session]);
		const there = this.#byKey.get(key);
		if (there !== undefined) {
			clearTimeout(there.timer);
			const before = there.socket;
			there.socket = socket;
			there.ctx = ctx;
			before?.close(CLOSE_MOVED, "moved");
			this.#process?.send(there.id, { size });
			return there;
		}
		const screen: Screen<Ctx> = {
			id: crypto.randomUUID(),
			key,
			person,
			session,
			chat: undefined,
			ctx,
			socket,
			used: Date.now(),
		};
		this.#byKey.set(key, screen);
		this.#byId.set(screen.id, screen);
		const theirs = [...this.#byKey.values()].filter((other) => other.person === person);
		if (theirs.length > MAX_SCREENS) this.#process?.endScreen(theirs[0]!.id);
		try {
			const signIn = await this.#host.signInOf(person, ctx);
			const folder = session === undefined ? undefined : await this.#folderOf(session, ctx);
			const pull = session === undefined ? undefined : await this.#host.pullOf(session, person);
			// Only a chat of theirs: a page could name any session.
			if (chat !== undefined && (await this.#host.pullOf(chat, person)) !== undefined) screen.chat ??= chat;
			if (this.#byId.get(screen.id) === screen) {
				const beside = {
					...(session === undefined ? {} : ({ discuss: true } as const)),
					...(folder === undefined ? {} : { folder }),
					...(pull === undefined ? {} : { pull }),
				};
				this.#running()?.start(screen.id, { person, cols: size[0], rows: size[1], ...signIn, ...beside });
			}
		} catch (error) {
			this.#end(screen, { end: true, error: `Your saved tokens can't be read now: ${(error as Error).message}` });
		}
		return screen;
	}

	/** Trail still shows pull requests when a session's folder can't be found. */
	async #folderOf(session: SessionId, ctx: Ctx): Promise<string | undefined> {
		try {
			return await this.#host.folderOf(session, ctx);
		} catch (error) {
			console.error("gefersonhess.trail: a session's folder can't be read", error);
			return undefined;
		}
	}

	#running(): TrailProcess | undefined {
		if (this.#closed) return undefined;
		if (this.#process === undefined || this.#process.ended) {
			const { command, args } = this.#host.program();
			this.#process = new TrailProcess(command, args, {
				onLine: (line, text) => this.#receive(line, text),
				onEnd: (reason) => {
					for (const screen of [...this.#byKey.values()]) this.#end(screen, { end: true, error: reason });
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

	#receive(line: Line, text: string): void {
		// Trail's last words come while it stops, when nothing here may be told any more.
		if (this.#closed) return;
		const followed = this.#following.get(line.screen);
		if (followed !== undefined) {
			if (line.waiting !== undefined) this.#host.waiting(followed, line.waiting);
			return;
		}
		const lent = this.#lent.get(line.screen);
		if (lent !== undefined) {
			lent(line);
			return;
		}
		if (line.answer !== undefined) {
			this.#asked.get(line.answer.id)?.(line.answer);
			return;
		}
		const screen = this.#byId.get(line.screen);
		if (screen === undefined) return;
		if (line.end === true) {
			this.#end(screen, { end: true, ...(line.error === undefined ? {} : { error: line.error }) });
			return;
		}
		if (line.discuss !== undefined) {
			void this.#discuss(screen, line.discuss);
			return;
		}
		const { socket } = screen;
		if (socket === undefined || socket.readyState !== socket.OPEN) return;
		if (socket.bufferedAmount > MAX_BACKLOG) {
			socket.terminate();
			return;
		}
		socket.send(text);
	}

	async #discuss(screen: Screen<Ctx>, said: Discuss): Promise<void> {
		const { socket, ctx, id } = screen;
		let answer: DiscussAnswer = {};
		try {
			const chat = said.folder === undefined ? undefined : await this.#host.chat(said, said.folder, ctx);
			const session = chat?.session ?? screen.session;
			if (session === undefined || socket === undefined) {
				answer = { error: "This screen isn't shown beside a session now." };
			} else if (chat === undefined || said.text !== "") {
				answer = await this.#host.discuss(session, said, `${id}:${said.id}`, ctx);
			}
			const sent = answer.error === undefined && answer.othersCanRead !== true;
			if (sent && chat !== undefined && chat.session !== screen.session) {
				screen.chat = chat.session;
				const shown = { ...chat, name: `${said.repo}#${said.number}`, write: said.text === "" };
				screen.socket?.send(JSON.stringify({ chat: shown } satisfies ToPage));
			}
		} catch (error) {
			answer = { error: (error as Error).message };
		}
		this.#process?.answer(id, said.id, answer);
	}

	#end(screen: Screen<Ctx>, last: ToPage): void {
		this.#forget(screen);
		screen.socket?.send(JSON.stringify(last));
		screen.socket?.close(CLOSE_ENDED, "ended");
	}

	#forget(screen: Screen<Ctx>): void {
		clearTimeout(screen.timer);
		this.#byId.delete(screen.id);
		if (this.#byKey.get(screen.key) === screen) this.#byKey.delete(screen.key);
	}
}

function read(text: string): FromPage | undefined {
	try {
		const message: unknown = JSON.parse(text);
		return checkValue(FromPage, message) === undefined ? (message as FromPage) : undefined;
	} catch {
		return undefined;
	}
}
