import {
	arr,
	bool,
	type Ctx,
	type Host,
	int,
	obj,
	opt,
	type PersonId,
	type PiRoamPrincipal,
	type Static,
	str,
	ThingId,
	Workspace,
	WorkspaceId,
	withTicks,
} from "@earendil-works/pi-roam/v1";
import { Things } from "@earendil-works/pi-roam/v1/server";
import { MyTrail } from "../trail/own.ts";
import { ReviewTarget } from "../trail/review-messages.ts";
import { ReviewKind, Shelf } from "./contract.ts";

/** One person's reviews, the newest first, and the place they are in. */
export const Kept = obj({
	shelf: opt(WorkspaceId),
	reviews: arr(
		obj({
			target: ReviewTarget,
			thing: ThingId,
			name: str(),
			seen: int({ min: 0 }),
			total: int({ min: 0 }),
			waiting: opt(int({ min: 0 })),
			drafts: opt(int({ min: 0 })),
			suggested: opt(int({ min: 0 })),
			sent: opt(bool()),
			over: opt(bool()),
		}),
	),
});
type Kept = Static<typeof Kept>;
type Caller = Ctx<PiRoamPrincipal>;
type Pull = NonNullable<ReviewTarget["pull"]>;

export type Mine = {
	readonly now: () => Kept;
	readonly keep: (kept: Kept, ctx: Caller) => Promise<unknown>;
	/** Runs as the server, which sees what was archived. */
	readonly root: Host<PiRoamPrincipal>["root"];
};
type Told = {
	readonly thing: ThingId;
	readonly name: string;
	readonly seen: number;
	readonly total: number;
	readonly waiting: number;
	readonly drafts: number;
	readonly suggested: number;
	readonly sent: boolean;
	readonly over: boolean;
};

const NOT_A_MAKER = "You may not start a review in this Pi: its owner can make you an editor.";

const keyOf = ({ pull, session }: ReviewTarget) =>
	pull === undefined ? `session ${session}` : `${pull.host}/${pull.repo}#${pull.number}`.toLowerCase();

/** Makes, names and removes each person's reviews as that person, one change of theirs at a time. */
export class Shelves {
	readonly #turns = new Map<PersonId, Promise<unknown>>();

	/** Their one review of `target`, made when there is none, with its chat from before beside it. */
	open(person: PersonId, mine: Mine, { target, name }: { target: ReviewTarget; name: string }, ctx: Caller) {
		return this.#inTurn(person, async () => {
			const key = keyOf(target);
			const before = await live(mine, ctx);
			const shelf = await shelfOf(before, mine, ctx);
			const found = before.reviews.find((review) => keyOf(review.target) === key);
			if (found !== undefined) return { workspace: shelf, thing: found.thing };
			const place = await on(shelf, "make", ctx);
			const { thing } = await place.makeThing({ kind: ReviewKind.name, name, input: { target } }, ctx);
			await mine.keep({ shelf, reviews: [{ target, thing, name, seen: 0, total: 0 }, ...before.reviews] }, ctx);
			for (const { thing } of before.reviews.filter(({ over }) => over === true))
				await removeFrom(shelf, thing, ctx);
			if (target.pull !== undefined) await bringChat(mine, target.pull, shelf, ctx);
			return { workspace: shelf, thing };
		});
	}

	/** Their place for reviews, made when there is none. */
	place(person: PersonId, mine: Mine, ctx: Caller): Promise<{ workspace: WorkspaceId }> {
		return this.#inTurn(person, async () => {
			const before = await live(mine, ctx);
			const shelf = await shelfOf(before, mine, ctx);
			if (shelf !== mine.now().shelf) await mine.keep({ ...before, shelf }, ctx);
			return { workspace: shelf };
		});
	}

	tell(person: PersonId, mine: Mine, { thing, over, ...told }: Told, ctx: Caller): Promise<null> {
		return this.#inTurn(person, async () => {
			const { shelf, reviews } = mine.now();
			const before = reviews.find((review) => review.thing === thing);
			if (shelf === undefined || before === undefined) return null;
			const now = { ...before, ...told, ...(over ? { over } : {}) };
			if (JSON.stringify(now) === JSON.stringify(before)) return null;
			if (now.name !== before.name)
				await (await on(shelf, "rename", ctx)).renameThing({ thing, name: now.name }, ctx);
			await mine.keep({ shelf, reviews: reviews.map((review) => (review === before ? now : review)) }, ctx);
			return null;
		});
	}

	remove(person: PersonId, mine: Mine, thing: ThingId, ctx: Caller): Promise<null> {
		return this.#inTurn(person, async () => {
			const { shelf, reviews } = mine.now();
			if (shelf === undefined || !reviews.some((review) => review.thing === thing)) return null;
			await removeFrom(shelf, thing, ctx);
			return null;
		});
	}

	#inTurn<T>(person: PersonId, work: () => Promise<T>): Promise<T> {
		const done = (this.#turns.get(person) ?? Promise.resolve()).then(work);
		this.#turns.set(
			person,
			done.catch(() => {}),
		);
		return done;
	}
}

async function on<T extends "make" | "move" | "rename">(workspace: WorkspaceId, tick: T, ctx: Caller) {
	const held = await ctx.get(Workspace, { workspace }).catch((error: unknown) => {
		throw (error as { readonly code?: string }).code === "forbidden" ? new Error(NOT_A_MAKER) : error;
	});
	const place = withTicks(held, tick);
	if (place === undefined) throw new Error(NOT_A_MAKER);
	return place;
}

async function removeFrom(shelf: WorkspaceId, thing: ThingId, ctx: Caller): Promise<void> {
	await (await on(shelf, "move", ctx)).removeThing({ thing }, ctx);
}

/** What they have, or nothing when they archived or deleted the place. */
async function live({ now, root }: Mine, ctx: Caller): Promise<Kept> {
	const kept = now();
	const { shelf } = kept;
	if (shelf === undefined) return { reviews: [] };
	const [found] = await root(async (own) => (await own.get(Things, {})).archivedOf({ workspaces: [shelf] }, own), ctx);
	return found?.archived === false ? kept : { reviews: [] };
}

const piOf = ({ root }: Mine, ctx: Caller): Promise<WorkspaceId> =>
	root(async (own) => (await own.get(Things, {})).pi({}, own), ctx);

const shelfOf = async ({ shelf }: Kept, mine: Mine, ctx: Caller) => shelf ?? (await newShelf(mine, ctx));

async function newShelf(mine: Mine, ctx: Caller): Promise<WorkspaceId> {
	const place = await on(await piOf(mine, ctx), "make", ctx);
	return (await place.makeWorkspace({ kind: Shelf.name, name: "Trail reviews", input: {} }, ctx)).workspace;
}

/** Puts the pull request's chat from before beside its review. Pi refuses one that the person moved, archived or may
 * not move, and it stays where it is. */
async function bringChat(mine: Mine, pull: Pull, shelf: WorkspaceId, ctx: Caller): Promise<void> {
	const { session } = await (await ctx.get(MyTrail, {})).chatOf(pull, ctx);
	if (session === null) return;
	try {
		await (await on(await piOf(mine, ctx), "move", ctx)).moveWorkspace({ workspace: session, to: shelf }, ctx);
	} catch {}
}
