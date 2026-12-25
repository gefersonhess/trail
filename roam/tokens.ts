import { mkdir, readFile, rename, writeFile } from "node:fs/promises";
import { dirname } from "node:path";
import type { Sealed } from "@earendil-works/pi-roam/v1/server/secrets";
import type { Token } from "./trail-process.ts";

type Kept = Record<string, Record<string, Sealed>>;

/** Pi Roam's vault: what only it can open again. */
export type TokenVault<Ctx> = {
	readonly seal: (value: Uint8Array, ctx: Ctx) => Promise<Sealed>;
	/** The value, or nothing when it can never be opened again. */
	readonly unseal: (sealed: Sealed, ctx: Ctx) => Promise<Uint8Array | undefined>;
};

/** Each person's GitHub tokens, sealed by the vault in a file that no backup of the Pi holds. */
export class Tokens<Ctx> {
	readonly #path: string;
	readonly #vault: TokenVault<Ctx>;
	#kept: Promise<Kept> | undefined;
	#writing: Promise<unknown> = Promise.resolve();

	constructor(path: string, vault: TokenVault<Ctx>) {
		this.#path = path;
		this.#vault = vault;
	}

	/** The hosts each person has a token for. */
	async saved(): Promise<Record<string, string[]>> {
		return Object.fromEntries(
			Object.entries(await this.#read()).map(([person, sealed]) => [person, Object.keys(sealed)]),
		);
	}

	async of(person: string, ctx: Ctx): Promise<readonly Token[]> {
		const tokens: Token[] = [];
		for (const [host, sealed] of Object.entries((await this.#read())[person] ?? {})) {
			const value = await this.#vault.unseal(sealed, ctx);
			if (value === undefined) {
				await this.remove(person, host);
				continue;
			}
			tokens.push({ host, token: new TextDecoder().decode(value) });
			value.fill(0);
		}
		return tokens;
	}

	async save(person: string, host: string, token: string, ctx: Ctx): Promise<void> {
		const sealed = await this.#vault.seal(new TextEncoder().encode(token), ctx);
		await this.#change((kept) => ({ ...kept, [person]: { ...kept[person], [host]: sealed } }));
	}

	remove(person: string, host: string): Promise<void> {
		return this.#change((kept) => {
			const { [host]: _, ...rest } = kept[person] ?? {};
			return { ...kept, [person]: rest };
		});
	}

	#read(): Promise<Kept> {
		this.#kept ??= readFile(this.#path, "utf8").then(
			(text) => JSON.parse(text) as Kept,
			(error: NodeJS.ErrnoException) => {
				if (error.code === "ENOENT") return {};
				this.#kept = undefined;
				throw error;
			},
		);
		return this.#kept;
	}

	#change(change: (kept: Kept) => Kept): Promise<void> {
		const written = this.#writing.then(async () => {
			const next = change(await this.#read());
			await mkdir(dirname(this.#path), { recursive: true, mode: 0o700 });
			await writeFile(`${this.#path}.new`, JSON.stringify(next), { mode: 0o600 });
			await rename(`${this.#path}.new`, this.#path);
			this.#kept = Promise.resolve(next);
		});
		this.#writing = written.catch(() => {});
		return written;
	}
}
