import {
	type Ctx,
	type FolderPath,
	type Host,
	NAME_MAX,
	type PersonId,
	type PiRoamPrincipal,
	type SessionId,
	sessionOf,
	until,
	Workspace,
	withTicks,
} from "@earendil-works/pi-roam/v1";
import { ThisDevice } from "@earendil-works/pi-roam/v1/environments";
import { callerKey, OneThing, SessionAccess, Things } from "@earendil-works/pi-roam/v1/server";
import { SessionWorkspace } from "@earendil-works/pi-roam/v1/sessions";
import { KeptFile } from "./kept.ts";

export type Pull = { readonly host: string; readonly repo: string; readonly number: number };
/** Where a chat is in the page's address: Pi's own workspace, and the session right below it. */
export type ChatPlace = { readonly pi: string; readonly session: SessionId };
type Person = Extract<PiRoamPrincipal, { kind: "person" }>;

const keyOf = ({ host, repo, number }: Pull) => `${host}/${repo}#${number}`;

function pullOf(key: string): Pull {
	const [, host = "", repo = "", number = ""] = /^([^/]+)\/(.+)#(\d+)$/.exec(key) ?? [];
	return { host, repo, number: Number(number) };
}

const NOT_A_MAKER = "You may not start a session in this Pi: its owner can make you an editor.";

function refused(error: unknown): never {
	if ((error as { readonly code?: string }).code === "forbidden") throw new Error(NOT_A_MAKER);
	throw error;
}

/** Each person's own chat for a pull request: a private session whose agent works in a checkout of it (docs/adr/0043). */
export class Chats {
	readonly #host: Pick<Host<PiRoamPrincipal>, "root">;
	readonly #kept: KeptFile<Record<string, Record<string, SessionId>>>;
	readonly #making = new Map<string, Promise<ChatPlace>>();

	constructor(host: Pick<Host<PiRoamPrincipal>, "root">, file: string) {
		this.#host = host;
		this.#kept = new KeptFile(file);
	}

	/** The pull request whose chat `session` is to `person`. */
	async pullOf(person: PersonId, session: SessionId): Promise<Pull | undefined> {
		const theirs = (await this.#kept.read())[person] ?? {};
		const key = Object.keys(theirs).find((pull) => theirs[pull] === session);
		return key === undefined ? undefined : pullOf(key);
	}

	/** The person's chat for `pull`, when one was made. */
	async of(person: PersonId, pull: Pull): Promise<SessionId | undefined> {
		return (await this.#kept.read())[person]?.[keyOf(pull)];
	}

	/** The person's chat for `pull`, made in `folder` when they have none that they can still write to. */
	open(pull: Pull, title: string, folder: string, ctx: Ctx<PiRoamPrincipal>, person: Person): Promise<ChatPlace> {
		const key = JSON.stringify([person.person, keyOf(pull)]);
		const making = this.#making.get(key) ?? this.#open(pull, title, folder, ctx, person);
		this.#making.set(key, making);
		return making.finally(() => this.#making.delete(key));
	}

	async #writable(session: SessionId, ctx: Ctx<PiRoamPrincipal>, person: Person): Promise<boolean> {
		const [found] = await this.#host.root(
			async (root) => (await root.get(Things, {})).archivedOf({ workspaces: [session] }, root),
			ctx,
		);
		if (found?.archived !== false) return false;
		const access = await ctx.get(SessionAccess, { session, callerKey: callerKey(person) });
		try {
			return (await until(access.answer, (now) => now !== undefined, ctx))?.ticks.includes("send") === true;
		} finally {
			access.release();
		}
	}

	async #open(
		pull: Pull,
		title: string,
		folder: string,
		ctx: Ctx<PiRoamPrincipal>,
		person: Person,
	): Promise<ChatPlace> {
		const { pi, machine } = await this.#host.root(async (root) => {
			const device = await root.get(OneThing, { kind: ThisDevice.name });
			try {
				return {
					pi: await (await root.get(Things, {})).pi({}, root),
					machine: await until(device.thing, (thing) => thing !== "", root),
				};
			} finally {
				device.release();
			}
		}, ctx);
		const before = (await this.#kept.read())[person.person]?.[keyOf(pull)];
		if (before !== undefined && (await this.#writable(before, ctx, person))) return { pi, session: before };
		const place = withTicks(await ctx.get(Workspace, { workspace: pi }).catch(refused), "make");
		if (place === undefined) throw new Error(NOT_A_MAKER);
		const { workspace } = await place.makeWorkspace(
			{
				kind: SessionWorkspace.name,
				name: `${pull.repo}#${pull.number} ${title}`.slice(0, NAME_MAX),
				input: { shared: false, location: { kind: "folder", location: { machine, folder: folder as FolderPath } } },
			},
			ctx,
		);
		const session = sessionOf(workspace);
		await this.#kept.change((kept) => ({
			...kept,
			[person.person]: { ...kept[person.person], [keyOf(pull)]: session },
		}));
		return { pi, session };
	}
}
