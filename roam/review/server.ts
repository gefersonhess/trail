import { join } from "node:path";
import {
	allow,
	constant,
	defineFacet,
	deny,
	map,
	method,
	obj,
	type Static,
	str,
	ThingId,
} from "@earendil-works/pi-roam/v1";
import { ServerRuntime, thingServer, workspaceServer } from "@earendil-works/pi-roam/v1/server";
import { KeptFile } from "../trail/kept.ts";
import { ReviewTarget } from "../trail/review-messages.ts";
import { MyReviews, ReviewKind, Shelf } from "./contract.ts";
import { reviewPlugin } from "./plugin.ts";
import { Kept, type Mine, Shelves } from "./shelves.ts";

const Target = reviewPlugin.thingValue(ReviewKind, "target", { version: 1, schema: ReviewTarget, empty: {} });

/** Everybody's reviews, as this plugin keeps them over a restart. */
const Everyone = reviewPlugin.local("everyone", {
	version: 1,
	params: {},
	members: {
		kept: map(Kept),
		keep: method(obj({ person: str(), kept: Kept })),
		gone: method(obj({ thing: ThingId })),
	},
});

export default defineFacet((host) => {
	workspaceServer(host, Shelf, {
		making: async () => ({ private: true }),
	});
	thingServer(host, ReviewKind, {
		values: [Target],
		implement: ({ thing, self }) => {
			const target = Target.at(self, thing);
			return { target: () => target.value };
		},
		making: async ({ thing, input }, ctx) => {
			await Target.start(thing, input.target, ctx);
		},
		deleted: async (thing, ctx) => {
			await (await ctx.get(Everyone, {})).gone({ thing }, ctx);
		},
	});
	host.serve(Everyone, (_params, own) => {
		const runtime = own.registry(ServerRuntime);
		const file = new KeptFile<Record<string, Static<typeof Kept>>>(
			join(runtime.value.stateDir, "gefersonhess.review.reviews.json"),
		);
		const kept = own.writable<Record<string, Static<typeof Kept>>>({});
		const read = async () => kept.set((await file.read()) as Record<string, Static<typeof Kept>>);
		own.open(read, () => {});
		const change = async (to: Parameters<typeof file.change>[0]) => {
			await file.change(to);
			await read();
			return null;
		};
		return {
			kept: own.derive([kept], ([now]) => now),
			keep: ({ person, kept }) => change((all) => ({ ...all, [person]: kept })),
			gone: ({ thing }) =>
				change((all) =>
					Object.fromEntries(
						Object.entries(all).map(([person, theirs]) => [
							person,
							{ ...theirs!, reviews: theirs!.reviews.filter((review) => review.thing !== thing) },
						]),
					),
				),
		};
	});
	const shelves = new Shelves();
	host.serve(
		MyReviews,
		(_params, _principal, { person }, own) => {
			const everyone = own.get(Everyone, {});
			const runtime = own.registry(ServerRuntime);
			const mine: Mine = {
				now: () => everyone.kept.value[person] ?? { reviews: [] },
				keep: (kept, ctx) => everyone.keep({ person, kept }, ctx),
				root: (...args) => runtime.value.host.root(...args),
			};
			return {
				reviews: own.derive([everyone.kept], ([all]) => {
					const { shelf, reviews } = all[person] ?? { reviews: [] };
					return shelf === undefined
						? []
						: reviews
								.filter(({ over }) => over !== true)
								.map(
									({
										thing,
										target,
										name,
										seen,
										total,
										waiting = 0,
										drafts = 0,
										suggested = 0,
										sent = false,
									}) => ({
										workspace: shelf,
										thing,
										target,
										name,
										seen,
										total,
										waiting,
										drafts,
										suggested,
										sent,
									}),
								);
				}),
				shelf: own.derive([everyone.kept], ([all]) => all[person]?.shelf ?? null),
				place: (_asked, ctx) => shelves.place(person, mine, ctx),
				open: (asked, ctx) => shelves.open(person, mine, asked, ctx),
				tell: (told, ctx) => shelves.tell(person, mine, told, ctx),
				remove: ({ thing }, ctx) => shelves.remove(person, mine, thing, ctx),
			};
		},
		{
			admit: (_params, principal) =>
				constant(principal.kind === "person" ? allow({ person: principal.person }) : NOT_A_PERSON),
		},
	);
});

const NOT_A_PERSON = deny("trail: only a person has reviews");
