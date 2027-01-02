import { mkdir, readFile, rename, writeFile } from "node:fs/promises";
import { dirname } from "node:path";

/** A JSON file only the server's user can read, whose changes are written one at a time and whole. */
export class KeptFile<T extends object> {
	readonly #path: string;
	#kept: Promise<Partial<T>> | undefined;
	#writing: Promise<unknown> = Promise.resolve();

	constructor(path: string) {
		this.#path = path;
	}

	read(): Promise<Partial<T>> {
		this.#kept ??= readFile(this.#path, "utf8").then(
			(text) => JSON.parse(text) as T,
			(error: NodeJS.ErrnoException) => {
				if (error.code === "ENOENT") return {};
				this.#kept = undefined;
				throw error;
			},
		);
		return this.#kept;
	}

	change(change: (kept: Partial<T>) => Partial<T>): Promise<void> {
		const written = this.#writing.then(async () => {
			const next = change(await this.read());
			await mkdir(dirname(this.#path), { recursive: true, mode: 0o700 });
			await writeFile(`${this.#path}.new`, JSON.stringify(next), { mode: 0o600 });
			await rename(`${this.#path}.new`, this.#path);
			this.#kept = Promise.resolve(next);
		});
		this.#writing = written.catch(() => {});
		return written;
	}
}
