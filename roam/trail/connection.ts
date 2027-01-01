import { type Context, isChordError, keepConnected, withAbortSignal } from "@earendil-works/pi-roam/v1";
import type { Action } from "@earendil-works/pi-roam/v1/web";
import { CLOSE_ENDED, CLOSE_MOVED } from "./screen-messages.ts";

export type ConnectionEvents<Told> = {
	readonly onOpen: () => void;
	readonly onMessage: (message: Told) => void;
	/** It opened in another tab, and stays there until this one asks. */
	readonly onMoved: () => void;
	readonly onLost: () => void;
};

/** A page's socket, opened again with a fresh address whenever it is lost, until the other side ends it or it moves. */
export class Connection<Says extends object, Told extends { readonly end?: true }> {
	readonly #address: (ctx: Context) => Promise<{ readonly url: string }>;
	readonly #run: Action["overlap"];
	readonly #events: ConnectionEvents<Told>;
	#socket: WebSocket | undefined;
	#final = false;
	#loop: { stop(): void } | undefined;

	constructor(
		address: (ctx: Context) => Promise<{ readonly url: string }>,
		run: Action["overlap"],
		events: ConnectionEvents<Told>,
	) {
		this.#address = address;
		this.#run = run;
		this.#events = events;
	}

	start(): void {
		this.#loop = keepConnected({
			open: (link) => {
				const abort = new AbortController();
				const closed: (() => void)[] = [];
				const end = () => {
					if (abort.signal.aborted) return;
					abort.abort();
					this.#socket?.close();
					this.#socket = undefined;
					for (const listener of closed) listener();
				};
				void this.#run((ctx) => this.#address(withAbortSignal(abort.signal, ctx))).then((asked) => {
					if (abort.signal.aborted) return;
					if (asked.kind === "failed") {
						this.#final = isChordError(asked.error) && asked.error.code === "forbidden";
						this.#events.onLost();
						end();
						return;
					}
					const socket = new WebSocket(new URL(asked.value.url, location.href.replace(/^http/, "ws")));
					this.#socket = socket;
					socket.onopen = () => {
						if (abort.signal.aborted) return;
						link.opened();
						this.#events.onOpen();
					};
					socket.onmessage = ({ data }) => {
						if (abort.signal.aborted) return;
						link.received();
						const message = JSON.parse(String(data)) as Told;
						if (message.end === true) this.#final = true;
						this.#events.onMessage(message);
					};
					socket.onclose = ({ code }) => {
						if (abort.signal.aborted) return;
						this.#final ||= code === CLOSE_ENDED || code === CLOSE_MOVED;
						if (code === CLOSE_MOVED) this.#events.onMoved();
						else if (!this.#final) this.#events.onLost();
						end();
					};
				});
				return { onClose: (listener) => void closed.push(listener), close: end };
			},
			onState: () => {},
			canRetry: async () => !this.#final,
			environment: {
				now: () => Date.now(),
				after: (ms, callback) => {
					const timer = setTimeout(callback, ms);
					return () => clearTimeout(timer);
				},
				online: () => navigator.onLine,
				onWake: (listener) => {
					const wake = () => {
						if (document.visibilityState === "visible") listener();
					};
					document.addEventListener("visibilitychange", wake);
					window.addEventListener("online", wake);
					window.addEventListener("pageshow", wake);
					return () => {
						document.removeEventListener("visibilitychange", wake);
						window.removeEventListener("online", wake);
						window.removeEventListener("pageshow", wake);
					};
				},
			},
		});
	}

	send(message: Says): void {
		if (this.#socket?.readyState === WebSocket.OPEN) this.#socket.send(JSON.stringify(message));
	}

	stop(): void {
		this.#final = true;
		this.#loop?.stop();
	}
}
