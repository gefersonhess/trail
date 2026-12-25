import { checkValue } from "@earendil-works/pi-roam/v1";
import type { WebSocketHandle } from "@earendil-works/pi-roam/v1/server";
import { CLOSE_ENDED, CLOSE_MOVED, CLOSE_REFUSED, FromPage, type ToPage } from "./screen-messages.ts";
import { type Line, type Token, TrailProcess } from "./trail-process.ts";

/** How long a screen goes on without a page: over a reload, or while a phone sleeps. */
const DETACHED_MS = 10 * 60 * 1000;
/** Past this many screens of one person, the one opened first ends. */
const MAX_SCREENS = 8;
/** Output a socket may hold unsent: a page that reads none of it is cut off, and comes back to a whole screen. */
const MAX_BACKLOG = 8 * 1024 * 1024;

export type Program = { readonly command: string; readonly args: readonly string[] };

type Screen = {
	/** Its name to `trail sessions`: never the page's, so no page can name another person's. */
	readonly id: string;
	readonly key: string;
	readonly person: string;
	socket: WebSocketHandle | undefined;
	timer?: ReturnType<typeof setTimeout>;
};

/** Every person's screens, each found by who Roam says is asking and the name their tab gave it. */
export class Screens<Ctx> {
	readonly #program: () => Program;
	readonly #tokensOf: (person: string, ctx: Ctx) => Promise<readonly Token[]>;
	readonly #byKey = new Map<string, Screen>();
	readonly #byId = new Map<string, Screen>();
	#process: TrailProcess | undefined;
	#closed = false;

	constructor(program: () => Program, tokensOf: (person: string, ctx: Ctx) => Promise<readonly Token[]>) {
		this.#program = program;
		this.#tokensOf = tokensOf;
	}

	/** Shows `person`'s screen `tab` on `socket`, starting it when there is none. */
	attach(socket: WebSocketHandle, person: string, tab: string, ctx: Ctx): void {
		let shown: Promise<Screen> | undefined;
		socket.on("message", (data: unknown, binary: boolean) => {
			const message = binary ? undefined : read(String(data));
			if (message === undefined) {
				socket.close(CLOSE_REFUSED, "refused");
				return;
			}
			if (shown === undefined) {
				// A page says its size first: a screen without one would draw rows nobody can see.
				if (message.size !== undefined) shown = this.#show(socket, person, tab, message.size, ctx);
				return;
			}
			void shown.then((screen) => {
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
		for (const screen of this.#byKey.values()) clearTimeout(screen.timer);
		await this.#process?.stop();
	}

	async #show(
		socket: WebSocketHandle,
		person: string,
		tab: string,
		size: readonly [number, number],
		ctx: Ctx,
	): Promise<Screen> {
		const key = JSON.stringify([person, tab]);
		const there = this.#byKey.get(key);
		if (there !== undefined) {
			clearTimeout(there.timer);
			const before = there.socket;
			there.socket = socket;
			before?.close(CLOSE_MOVED, "moved");
			this.#process?.send(there.id, { size });
			return there;
		}
		const screen: Screen = { id: crypto.randomUUID(), key, person, socket };
		this.#byKey.set(key, screen);
		this.#byId.set(screen.id, screen);
		const theirs = [...this.#byKey.values()].filter((other) => other.person === person);
		if (theirs.length > MAX_SCREENS) this.#process?.endScreen(theirs[0]!.id);
		try {
			const tokens = await this.#tokensOf(person, ctx);
			if (this.#byId.get(screen.id) === screen) {
				this.#running()?.start(screen.id, { person, cols: size[0], rows: size[1], tokens });
			}
		} catch (error) {
			this.#end(screen, { end: true, error: `Your saved tokens can't be read now: ${(error as Error).message}` });
		}
		return screen;
	}

	#running(): TrailProcess | undefined {
		if (this.#closed) return undefined;
		if (this.#process === undefined || this.#process.ended) {
			const { command, args } = this.#program();
			this.#process = new TrailProcess(command, args, {
				onLine: (line, text) => this.#receive(line, text),
				onEnd: (reason) => {
					for (const screen of [...this.#byKey.values()]) this.#end(screen, { end: true, error: reason });
				},
			});
		}
		return this.#process;
	}

	#receive(line: Line, text: string): void {
		const screen = this.#byId.get(line.screen);
		if (screen === undefined) return;
		if (line.end === true) {
			this.#end(screen, { end: true, ...(line.error === undefined ? {} : { error: line.error }) });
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

	#end(screen: Screen, last: ToPage): void {
		this.#forget(screen);
		screen.socket?.send(JSON.stringify(last));
		screen.socket?.close(CLOSE_ENDED, "ended");
	}

	#forget(screen: Screen): void {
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
