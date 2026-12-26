import type { Sealed } from "@earendil-works/pi-roam/v1/server/secrets";
import { KeptFile } from "./kept.ts";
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
	readonly #file: KeptFile<Kept>;
	readonly #vault: TokenVault<Ctx>;

	constructor(path: string, vault: TokenVault<Ctx>) {
		this.#file = new KeptFile(path);
		this.#vault = vault;
	}

	/** The hosts each person has a token for. */
	async saved(): Promise<Record<string, string[]>> {
		return Object.fromEntries(
			Object.entries(await this.#file.read()).map(([person, sealed]) => [person, Object.keys(sealed ?? {})]),
		);
	}

	async of(person: string, ctx: Ctx): Promise<readonly Token[]> {
		const tokens: Token[] = [];
		for (const [host, sealed] of Object.entries((await this.#file.read())[person] ?? {})) {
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
		await this.#file.change((kept) => ({ ...kept, [person]: { ...kept[person], [host]: sealed } }));
	}

	remove(person: string, host: string): Promise<void> {
		return this.#file.change((kept) => {
			const { [host]: _, ...rest } = kept[person] ?? {};
			return { ...kept, [person]: rest };
		});
	}
}
