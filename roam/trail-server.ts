import { type ChildProcess, spawn } from "node:child_process";
import { createInterface } from "node:readline";

const PROTOCOL_VERSION = "1.0";
const STDERR_LINES = 5;
const STOP_TIMEOUT_MS = 5_000;
const MAX_OPEN_REVIEWS = 20;

type Answer = { readonly id?: number; readonly result?: unknown; readonly error?: { readonly message: string } };
type Waiting = { resolve(result: unknown): void; reject(error: Error): void };

export class TrailError extends Error {}

export class TrailServer {
	#running: Running | undefined;
	#closed = false;

	async open(params: { repo: string; base: string; head: string }): Promise<{ review: string; files: RawFile[] }> {
		const running = this.#start();
		await running.ready;
		const { review, files } = (await running.request("review/open", {
			repo: { path: params.repo },
			base: params.base,
			head: params.head,
		})) as { review: string; files: RawFile[] };
		running.reviews.push(review);
		if (running.reviews.length > MAX_OPEN_REVIEWS) {
			await running.request("review/close", { review: running.reviews.shift() });
		}
		return { review: `${running.id}/${review}`, files };
	}

	async fileDiff(handle: string, path: string): Promise<unknown> {
		const [id, review] = handle.split("/");
		const running = this.#running;
		if (running === undefined || running.ended || running.id !== id || !running.reviews.includes(review ?? "")) {
			throw new TrailError("This review is no longer open. Open it again.");
		}
		return running.request("review/fileDiff", { review, path });
	}

	async close(): Promise<void> {
		this.#closed = true;
		await this.#running?.stop();
	}

	#start(): Running {
		if (this.#closed) throw new TrailError("The Trail plugin is stopping.");
		if (this.#running === undefined || this.#running.ended) this.#running = new Running();
		return this.#running;
	}
}

export type RawFile = { path: string; oldPath?: string; status: string; binary?: boolean };

class Running {
	readonly id = crypto.randomUUID();
	readonly ready: Promise<unknown>;
	readonly reviews: string[] = [];
	ended = false;
	readonly #child: ChildProcess;
	readonly #exited: Promise<unknown>;
	readonly #waiting = new Map<number, Waiting>();
	#nextId = 1;
	#stderr: string[] = [];

	constructor() {
		const child = spawn("trail-server", { stdio: ["pipe", "pipe", "pipe"] });
		this.#child = child;
		child.on("error", (error: NodeJS.ErrnoException) =>
			this.#end(
				error.code === "ENOENT"
					? "trail-server isn't on the PATH of the Pi Roam server."
					: `trail-server didn't start: ${error.message}`,
			),
		);
		this.#exited = new Promise((resolve) => {
			child.once("close", (code, signal) => {
				this.#end([`trail-server stopped (${signal ?? `exit code ${code}`}).`, ...this.#stderr].join("\n"));
				resolve(undefined);
			});
		});
		// A write to a server that is gone fails here too; its "close" already says why.
		child.stdin.on("error", () => {});
		createInterface({ input: child.stdout }).on("line", (line) => this.#receive(line));
		createInterface({ input: child.stderr }).on("line", (line) => {
			this.#stderr = [...this.#stderr, line].slice(-STDERR_LINES);
		});
		this.ready = this.request("initialize", {
			protocolVersion: PROTOCOL_VERSION,
			client: { name: "trail-roam", version: "0.1.0" },
		});
	}

	request(method: string, params: unknown): Promise<unknown> {
		if (this.ended) return Promise.reject(new TrailError("trail-server stopped."));
		const id = this.#nextId++;
		return new Promise((resolve, reject) => {
			this.#waiting.set(id, { resolve, reject });
			this.#child.stdin?.write(`${JSON.stringify({ jsonrpc: "2.0", id, method, params })}\n`);
		});
	}

	async stop(): Promise<void> {
		if (this.ended) return;
		this.#child.stdin?.end();
		const timer = setTimeout(() => this.#child.kill("SIGKILL"), STOP_TIMEOUT_MS);
		await this.#exited;
		clearTimeout(timer);
	}

	#receive(line: string): void {
		let answer: Answer;
		try {
			answer = JSON.parse(line) as Answer;
		} catch {
			this.#end(`trail-server answered something that isn't JSON: ${line.slice(0, 200)}`);
			this.#child.kill("SIGKILL");
			return;
		}
		if (answer.id === undefined) return;
		const waiting = this.#waiting.get(answer.id);
		this.#waiting.delete(answer.id);
		if (answer.error !== undefined) waiting?.reject(new TrailError(answer.error.message));
		else waiting?.resolve(answer.result);
	}

	#end(reason: string): void {
		if (this.ended) return;
		this.ended = true;
		for (const { reject } of this.#waiting.values()) reject(new TrailError(reason));
		this.#waiting.clear();
	}
}
