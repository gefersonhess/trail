import type { CallSpot, Outline, Stop } from "../trail/review-messages.ts";
import { atNode, atStop, type Files, landed, nameOf, nodeOf, type Spot, stopAt, stopName, stopSeen } from "./model.ts";

/** Where the reviewer is, how they got there, and what a line above the code says about the last move. */
export type Nav = {
	/** Undefined on the overview. */
	readonly here: Spot | undefined;
	readonly back: readonly (Spot | undefined)[];
	readonly forward: readonly (Spot | undefined)[];
	readonly say: string;
	/** The function they came from, while the jump to another branch is fresh. */
	readonly was?: string;
};

export const START: Nav = { here: undefined, back: [], forward: [], say: "" };

/** What a move reads. */
export type Ground = {
	readonly outline: Outline;
	readonly files: Files;
	readonly seen: ReadonlySet<string>;
};

const MAX_BACK = 200;

const said = (nav: Nav, say: string): Nav => ({ here: nav.here, back: nav.back, forward: nav.forward, say });

/** Goes to `spot`, keeping the line they were on for the way back. */
export function goTo(nav: Nav, spot: Spot | undefined, files: Files, say = "", was?: string): Nav {
	const { here } = nav;
	return {
		here: spot === undefined ? undefined : landed(spot, files),
		back: [...nav.back, here].slice(-MAX_BACK),
		forward: [],
		say,
		...(was === undefined ? {} : { was }),
	};
}

/** The stop before or after the one they are at; between stops, by where the tree shows what is on screen. */
export function beside({ outline }: Pick<Ground, "outline">, here: Spot | undefined, way: 1 | -1): Stop | undefined {
	const { stops, paths } = outline;
	if (here === undefined) return way === 1 ? stops[0] : undefined;
	const at = stopAt(outline, here);
	if (at >= 0) return stops[at + way];
	const onPath = here.route.findLast((id) => paths[here.path]?.rows.some(({ node }) => node === id));
	const rows = paths[here.path]?.rows ?? [];
	const from = rows.findIndex(({ node, chain }) => (chain ?? [node]).includes(onPath ?? ""));
	if (from < 0) return way === 1 ? stops[0] : undefined;
	const below = stops.findIndex(
		(stop) =>
			stop.path > here.path ||
			stop.path < 0 ||
			(stop.path === here.path && rows.findIndex((row) => row.at === stop.row) >= from),
	);
	return stops[(below < 0 ? stops.length : below) + (way === 1 ? 0 : -1)];
}

const kindOf = ({ paths }: Outline, { path, row, node }: Stop): "call" | "type" | "file" => {
	if (node === undefined) return "file";
	return paths[path]?.rows.find((one) => one.at === row)?.type === true ? "type" : "call";
};

const callersOf = ({ callers }: Outline, id: string) => callers[id] ?? [];

/** How the next stop hangs together with what is on screen, for the line above the code. */
export function howNext(outline: Outline, here: Spot, next: Stop): string {
	const kind = kindOf(outline, next);
	if (kind !== "call") return kind === "type" ? "a type" : "a file";
	if (here.node === undefined) return "";
	if (callersOf(outline, next.node!).some(({ node }) => node === here.node)) return "called here";
	const way = atStop(outline, next)?.route ?? [];
	if (way.includes(here.node) || callersOf(outline, here.node).some(({ node }) => node === next.node)) return "";
	return "another branch";
}

function jump(nav: Nav, { outline, files }: Ground, stop: Stop): Nav {
	const { here } = nav;
	const to = atStop(outline, stop);
	if (to === undefined) return nav;
	if (here === undefined) return goTo(nav, to, files);
	const now = outline.stops[stopAt(outline, here)];
	const [from, kind] = [now === undefined ? "call" : kindOf(outline, now), kindOf(outline, stop)];
	if (kind === "call" && howNext(outline, here, stop) === "another branch") {
		const caller = to.route.at(-2);
		const left =
			here.node === undefined || from !== "call" ? "" : `${nameOf(outline, here.node)} does not call this. `;
		const branch =
			caller === undefined
				? `${stopName(outline, stop)} starts a path of its own.`
				: `You are on another branch: ${nameOf(outline, caller)} calls ${stopName(outline, stop)}.`;
		return goTo(nav, to, files, left + branch, here.node);
	}
	const say =
		kind === from
			? ""
			: kind === "type"
				? "Next are the types that changed."
				: kind === "file"
					? "Next are the tests and files outside the paths."
					: "";
	return goTo(nav, to, files, say, say === "" ? undefined : here.node);
}

/** The next or the previous change, in the order of the numbers. */
export function step(nav: Nav, ground: Ground, way: 1 | -1): Nav {
	const { outline, seen } = ground;
	const to = beside(ground, nav.here, way);
	if (to !== undefined) return jump(nav, ground, to);
	if (way === -1) return said(nav, "This is the first one.");
	const left = outline.stops.filter((stop) => !stopSeen(outline, stop, seen)).length;
	return said(
		nav,
		`That was the last one. ${left === 0 ? "You have seen everything." : `${left} not seen yet, ]u goes to the next.`}`,
	);
}

/** The next change not seen yet, from here on and then from the start. */
export function unseen(nav: Nav, ground: Ground): Nav {
	const { outline, seen } = ground;
	const at = nav.here === undefined ? -1 : stopAt(outline, nav.here);
	const next = [...outline.stops.slice(at + 1), ...outline.stops.slice(0, Math.max(at, 0))].find(
		(stop) => !stopSeen(outline, stop, seen),
	);
	return next === undefined ? said(nav, "You have seen everything.") : jump(nav, ground, next);
}

/** The calls into the review a line makes, from left to right. */
export const callsOn = (files: Files, here: Spot): readonly CallSpot[] =>
	here.side === "base"
		? []
		: (files[here.file]?.calls ?? []).filter(
				({ line, from }) => line === here.line && (here.node === undefined || from === here.node),
			);

/** Into the `nth` call on the line, or to the next line that has one. */
export function into(nav: Nav, { outline, files }: Ground, nth: number): Nav {
	const { here } = nav;
	if (here === undefined) return nav;
	const calls = callsOn(files, here);
	if (calls.length === 0) {
		const next = (files[here.file]?.calls ?? []).find(
			({ line, from }) => line > here.line && (here.node === undefined || from === here.node),
		);
		if (next === undefined) return said(nav, "No more calls into the path from here.");
		return { ...said(nav, ""), here: { ...here, side: "head", line: next.line, at: Math.max(0, next.at) } };
	}
	const { from, to } = calls[Math.min(nth, calls.length) - 1]!;
	const path = here.path < 0 ? (callersOf(outline, to).find(({ node }) => node === from)?.path ?? 0) : here.path;
	const route = here.node === from ? here.route : (atNode(outline, from, path)?.route ?? [from]);
	const spot = atNode(outline, to, path, [...route, to]);
	if (spot === undefined) return nav;
	const others = callersOf(outline, to).filter(({ node }) => node !== from);
	const usual = atNode(outline, to, path)?.route.at(-2);
	const say =
		others.length === 0 || usual === undefined || usual === from
			? ""
			: `You came in from ${nameOf(outline, from)}. ${others.map(({ node }) => nameOf(outline, node)).join(", ")} ${others.length === 1 ? "calls" : "call"} ${nameOf(outline, to)} too.`;
	return goTo({ ...nav, here: { ...here, route } }, spot, files, say);
}

/** Who calls the function on screen, the one they came by first. */
export function ways(outline: Outline, here: Spot | undefined): readonly string[] {
	if (here?.node === undefined) return [];
	const came = here.route.at(-2);
	const callers = callersOf(outline, here.node).map(({ node }) => node);
	return came === undefined ? callers : [came, ...callers.filter((id) => id !== came)];
}

/** Out to the line that calls the function on screen: its `nth` caller. */
export function out(nav: Nav, { outline, files }: Ground, nth: number): Nav {
	const { here } = nav;
	if (here === undefined) return nav;
	const to = ways(outline, here)[nth - 1];
	if (here.node === undefined || to === undefined) {
		const first = here.node !== undefined && here.route.length < 2;
		return said(
			nav,
			first ? `${nameOf(outline, here.node!)} is where this path starts.` : "Nothing else calls this.",
		);
	}
	const came = to === here.route.at(-2);
	const sites = callersOf(outline, here.node).find(({ node }) => node === to);
	const path = came ? here.path : (sites?.path ?? here.path);
	const spot = atNode(outline, to, path, came ? here.route.slice(0, -1) : undefined);
	if (spot === undefined) return nav;
	const before = nav.back.findLast((one) => one?.node === to && sites?.lines.includes(one.line));
	const line = before?.line ?? sites?.lines[0];
	return goTo(nav, line === undefined ? spot : { ...spot, side: "head", line, on: { call: here.node } }, files);
}

/** To the exact line before the last move, or after it. */
export function again(nav: Nav, way: "back" | "forward"): Nav {
	const list = nav[way];
	if (list.length === 0) return said(nav, way === "back" ? "This is where you started." : "Nothing to go forward to.");
	const here = list.at(-1);
	return way === "back"
		? { here, back: list.slice(0, -1), forward: [...nav.forward, nav.here], say: "" }
		: { here, back: [...nav.back, nav.here], forward: list.slice(0, -1), say: "" };
}

/** The same place once a newer version is on screen, or the overview when it is gone. */
export function renewed(nav: Nav, before: Outline, now: Outline): Nav {
	const move = (spot: Spot | undefined): Spot | undefined => {
		if (spot === undefined) return undefined;
		const [was, is] = [nodeOf(before, spot.node), nodeOf(now, spot.node)];
		if (spot.node !== undefined && is !== undefined) {
			const path = now.paths[spot.path]?.rows.some(
				(row) => row.node === spot.node || row.chain?.includes(spot.node!),
			)
				? spot.path
				: now.paths.findIndex(({ rows }) => rows.some((row) => row.node === spot.node));
			const start = was === undefined || spot.side === "base" ? 0 : is.lines[0] - was.lines[0];
			const line =
				spot.side === "base" ? spot.line : Math.min(Math.max(spot.line + start, is.lines[0]), is.lines[1]);
			const route = spot.route.filter((id) => now.nodes[id] !== undefined);
			return { ...spot, path, file: is.file, line, route };
		}
		if (!now.files.some(({ path }) => path === spot.file)) return undefined;
		const { node: _, ...rest } = spot;
		return { ...rest, path: -1, route: [] };
	};
	const here = move(nav.here);
	const gone = nav.here !== undefined && here === undefined;
	return {
		here,
		back: nav.back.map(move),
		forward: nav.forward.map(move),
		say: gone ? "What you were reading is not part of the change any more." : nav.say,
	};
}
