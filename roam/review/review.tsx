import type { ThingId } from "@earendil-works/pi-roam/v1";
import { useMessages } from "@earendil-works/pi-roam/v1/web";
import {
	type CSSProperties,
	type KeyboardEvent,
	type MouseEvent,
	type PointerEvent,
	useCallback,
	useEffect,
	useEffectEvent,
	useMemo,
	useRef,
	useState,
	useSyncExternalStore,
} from "react";
import { createPortal } from "react-dom";
import type { CodeLine, Side } from "../trail/review-messages.ts";
import type { ReviewClient } from "./client.ts";
import type { CodeHandle } from "./code.tsx";
import { useKept } from "./kept.ts";
import { KeyPage } from "./key-page.tsx";
import { type Command, PEEKS, press } from "./keys.ts";
import { messages } from "./messages.ts";
import { atFile, atRow, fileName, hunksOf, nameOf, type Spot, seenOf, stopAt, stopName, stopSeen } from "./model.ts";
import { beside, goTo, howNext, type Nav, renewed, START } from "./moves.ts";
import { Overview } from "./overview.tsx";
import { PathMenu, PLACES, usePathPlace } from "./path-place.tsx";
import { useRailSlot } from "./rail-slot.ts";
import { Reading, useReading } from "./reading.tsx";
import css from "./review.module.css";
import { hunkAt, isInside, lineOfRow, type Row } from "./rows.ts";
import { indexOf, toRow, travel, type View } from "./travel.ts";
import { Band, Tree, type TreeProps } from "./tree.tsx";
import { itemAt, type TreeItem, treeOf } from "./tree-rows.ts";
import { opened, Window, type WindowHandle } from "./window.tsx";

/** How long lines stay on screen before they count as seen. */
const SEEN_MS = 400;
const KEEP_MS = 1_000;
/** As high as the window is drawn. */
const WINDOW = 264;
const NO_LINES: readonly CodeLine[] = [];
const WIDTHS = { least: 160, most: 640 };
const NONE: ReadonlySet<number> = new Set();

const toggled = (set: ReadonlySet<number>, one: number): ReadonlySet<number> => {
	const now = new Set(set);
	if (!now.delete(one)) now.add(one);
	return now;
};

export type ReviewProps = {
	readonly client: ReviewClient;
	/** The review in Pi Roam, whose place in the sidebar can hold the path. */
	readonly thing?: ThingId;
	readonly onAgain: () => void;
};

/** A review on screen: its call tree, its code, and the keys that move through both. */
export function Review({ client, thing, onAgain }: ReviewProps) {
	const { t } = useMessages(messages);
	const known = useSyncExternalStore(client.subscribe, client.known);
	const { outline, marks, files, about } = known;
	const [nav, setNav] = useState<Nav>(START);
	const [shown, setShown] = useState(outline);
	const [split, setSplit] = useKept("split", false);
	const [width, setWidth] = useKept<number | undefined>("width", undefined);
	const place = usePathPlace(split);
	const slot = useRailSlot(thing);
	const [anchor, setAnchor] = useState<number>();
	const [typed, setTyped] = useState("");
	const [moves, setMoves] = useState(0);
	const [treeCursor, setTreeCursor] = useState<number>();
	const [part, setPart] = useState<"paths" | "types" | "files">();
	const [tree, setTree] = useState({ folded: NONE, whole: NONE });
	const [help, setHelp] = useState(false);
	const [peek, setPeek] = useState<{ readonly nav: Nav; readonly top: number }>();
	const root = useRef<HTMLDivElement>(null);
	const code = useRef<CodeHandle>(null);
	const window = useRef<WindowHandle>(null);

	if (outline !== shown) {
		setShown(outline);
		setAnchor(undefined);
		setTreeCursor(undefined);
		setPeek(undefined);
		if (outline !== undefined && shown !== undefined) setNav(renewed(nav, shown, outline));
		else if (outline !== undefined) setNav({ ...START, here: kept(outline, marks?.place) });
	}

	const seen = useMemo(() => seenOf(marks), [marks]);
	const read = useReading(outline, files, nav, split);
	const { now, here, node, lines, rows, row } = read;
	const items = useMemo(() => (outline === undefined ? [] : treeOf(outline, tree)), [outline, tree]);
	const ground = outline === undefined ? undefined : { outline, files, seen };
	const view = (): View => ({ lines, rows, row, split, screen: code.current?.shown() ?? [row, row] });

	const wanted = [here?.file, peek?.nav.here?.file];
	const [path, peeked] = wanted;
	useEffect(() => {
		for (const one of [path, peeked]) if (one !== undefined && outline !== undefined) client.want(one);
	}, [client, path, peeked, outline]);
	useEffect(() => root.current?.focus({ preventScroll: true }), []);

	const [side, line, at] = [here?.side, here?.line, here?.node];
	useEffect(() => {
		if (path === undefined || side === undefined || line === undefined) return;
		const timer = setTimeout(
			() => client.keep({ file: path, side, line, ...(at === undefined ? {} : { node: at }) }),
			KEEP_MS,
		);
		return () => clearTimeout(timer);
	}, [client, path, side, line, at]);

	const go = (to: Nav) => {
		if (to.back !== nav.back || to.forward !== nav.forward) {
			setMoves(moves + 1);
			setAnchor(undefined);
			setPart(undefined);
		}
		setNav(to);
	};
	/** Shows where a move leads in the window, under the line, and leaves the review where it is. */
	const open = (to: Nav) => {
		const from = code.current?.below(row);
		if (to.here === undefined || to.back === now.back || from === undefined) {
			return setNav({ ...now, say: to.say === "" ? t("nothingThere") : to.say });
		}
		const under = from.end + WINDOW <= from.height;
		const top = under ? from.end : Math.max(0, Math.min(from.end - from.row, from.height) - WINDOW);
		setPeek({ nav: { ...to, back: [now.here], forward: [] }, top });
	};
	const moved = (to: Nav, inWindow: boolean) => (inWindow ? open(to) : go(to));

	const mark = (hunks: readonly string[]) => client.mark(hunks, !hunks.every((id) => seen.has(id)));
	const pick = (item: TreeItem, inWindow: boolean) => {
		if (outline === undefined) return;
		switch (item.kind) {
			case "path":
				setTree({ ...tree, folded: toggled(tree.folded, item.path) });
				return;
			case "more":
				setTree({ ...tree, whole: toggled(tree.whole, item.path) });
				return;
			case "row":
			case "file": {
				const spot = item.kind === "file" ? atFile(outline, item.file) : atRow(outline, item.path, item.index);
				if (spot !== undefined) moved(goTo(now, spot, files), inWindow && here !== undefined);
				setTreeCursor(undefined);
			}
		}
	};

	/** What a command does in the tree, or false when it does the same as anywhere. */
	const inTree = (command: Command): boolean => {
		if (treeCursor === undefined) return false;
		const stops = items.flatMap((item, i) => (item.kind === "types" || item.kind === "files" ? [] : [i]));
		const at = stops.indexOf(treeCursor);
		const to = { down: at + 1, up: at - 1, top: 0, bottom: stops.length - 1 }[command as string];
		if (to !== undefined) setTreeCursor(stops[Math.min(Math.max(to, 0), stops.length - 1)]);
		else if (command === "open" || command === "unfold" || command === "right") pick(items[treeCursor]!, false);
		else if (command === "escape" || command === "tree" || command === "left") setTreeCursor(undefined);
		else return false;
		return true;
	};

	const run = (command: Command, count: number | undefined) => {
		if (help) {
			setHelp(false);
			if (command === "escape" || command === "keys") return;
		}
		switch (command) {
			case "keys":
				return setHelp(true);
			case "pathHide":
				return place.hide();
			case "pathLeft":
			case "pathTop":
			case "pathBottom":
			case "pathSidebar":
				return place.put(PLACES[command]);
		}
		if (peek !== undefined) return window.current?.run(command, count);
		if (command === "split") return setSplit(!split);
		if (inTree(command) || ground === undefined) return;
		if (command === "tree") {
			if (place.hidden) place.hide();
			const at = itemAt(ground.outline, items, here);
			return setTreeCursor(at < 0 ? items.findIndex(({ kind }) => kind !== "files") : at);
		}
		const inWindow = PEEKS[command];
		const to = travel(inWindow ?? command, count, now, ground, view());
		if (to !== undefined) return inWindow === undefined ? go(to) : open(to);
		if (here === undefined) return;
		switch (command) {
			case "center":
				return code.current?.center(row);
			case "fold":
				return read.fold();
			case "open":
			case "unfold":
				return read.unfold(row);
			case "select":
				return setAnchor(anchor === undefined ? row : undefined);
			case "copy": {
				const picked = selected ?? [row, row];
				void navigator.clipboard?.writeText(textOf(rows.slice(picked[0], picked[1] + 1), lines, here.side));
				return setAnchor(undefined);
			}
			case "seenHunk": {
				const hunk = hunkAt(ground.outline, here.file, lines[indexOf(lines, here)]);
				if (hunk !== undefined) mark([hunk]);
				return;
			}
			case "seenPath": {
				const stops = ground.outline.stops.filter((stop) =>
					here.path < 0 ? stop.node === undefined && stop.file === here.file : stop.path === here.path,
				);
				return mark([...new Set(stops.flatMap((stop) => hunksOf(ground.outline, stop)))]);
			}
			case "escape":
				return setAnchor(undefined);
		}
	};

	const keydown = (event: KeyboardEvent) => {
		if (
			event.nativeEvent.isComposing ||
			(event.target as Element).closest("input, textarea, [contenteditable]") !== null
		)
			return;
		const pressed = press(typed, event.nativeEvent);
		if (pressed === undefined) return;
		event.preventDefault();
		setTyped(pressed.typed);
		if ("command" in pressed) run(pressed.command, pressed.count);
	};

	const inHunks = useMemo(() => {
		const byHunk = new Map<string, number[]>();
		if (outline === undefined || path === undefined) return byHunk;
		lines.forEach((one, i) => {
			if (one.k === "same" || !isInside(one, node)) return;
			const hunk = hunkAt(outline, path, one);
			if (hunk !== undefined) byHunk.set(hunk, [...(byHunk.get(hunk) ?? []), i]);
		});
		return byHunk;
	}, [outline, path, lines, node]);
	const looked = useRef<{ lines: readonly CodeLine[]; at: Set<number> }>({ lines: NO_LINES, at: new Set() });
	const look = useEffectEvent((first: number, last: number) => {
		if (document.visibilityState !== "visible") return;
		if (looked.current.lines !== lines) looked.current = { lines, at: new Set() };
		for (const one of rows.slice(first, last + 1)) {
			if (one.dim || one.kind === "fold") continue;
			for (const i of one.kind === "line" ? [one.line] : [one.left, one.right])
				if (i !== undefined) looked.current.at.add(i);
		}
		const done = [...inHunks].filter(([id, all]) => !seen.has(id) && all.every((i) => looked.current.at.has(i)));
		if (done.length > 0)
			client.mark(
				done.map(([id]) => id),
				true,
			);
	});
	const looking = useRef<ReturnType<typeof setTimeout>>(undefined);
	/** A button can go away with its click, and the keys must keep working. */
	const keepFocus = (event: MouseEvent) => {
		if ((event.target as Element).closest("button") === null) return;
		event.preventDefault();
		root.current?.focus({ preventScroll: true });
	};

	const onShown = useCallback((first: number, last: number) => {
		clearTimeout(looking.current);
		looking.current = setTimeout(() => look(first, last), SEEN_MS);
	}, []);
	useEffect(() => () => clearTimeout(looking.current), []);

	const selected = anchor === undefined ? undefined : ([Math.min(anchor, row), Math.max(anchor, row)] as const);
	const problem =
		known.link === "ended" ? (known.error ?? t("ended")) : about?.status === "failed" ? about.error : undefined;
	const openAgain =
		known.link === "moved" || known.link === "ended" || (about?.status === "failed" && outline === undefined) ? (
			<button onClick={onAgain} type="button">
				{t(known.link === "moved" ? "useHere" : known.link === "ended" ? "openAgain" : "tryAgain")}
			</button>
		) : null;
	if (outline === undefined || about === undefined) {
		return (
			// biome-ignore lint/a11y/noNoninteractiveTabindex: it takes the keys once the review shows.
			<div className={`${css.look} ${css.review}`} ref={root} tabIndex={0}>
				<div className={css.wait} role={problem === undefined ? "status" : "alert"}>
					{known.link === "moved" ? t("moved") : (problem ?? t(known.link === "live" ? "opening" : "connecting"))}
					{openAgain}
				</div>
			</div>
		);
	}

	const count = outline.stops.length;
	const seenCount = outline.stops.filter((stop) => stopSeen(outline, stop, seen)).length;
	const progress =
		about.status === "loading"
			? t("loading")
			: about.status === "walking"
				? t("walking", about.done, about.total)
				: about.newer
					? t("newer")
					: "";
	const where = place.hidden ? undefined : place.at === "sidebar" && slot === undefined ? "top" : place.at;
	const treeProps: TreeProps = {
		cursor: treeCursor,
		folded: tree.folded,
		here,
		items,
		onOverview: () => run("overview", 1),
		onPick: pick,
		outline,
		peek: peek?.nav.here?.node ?? peek?.nav.here?.file,
		seen,
		was: nav.was,
	};
	const band = where === "top" || where === "bottom" ? <Band {...treeProps} onPart={setPart} part={part} /> : null;
	const pathChosen = (command: Command) => {
		setTyped("");
		run(command, undefined);
	};

	return (
		// biome-ignore lint/a11y/noStaticElementInteractions: the keys are for everything in the review.
		<div
			className={`${css.look} ${css.review}`}
			onKeyDown={keydown}
			onMouseDown={keepFocus}
			ref={root}
			// biome-ignore lint/a11y/noNoninteractiveTabindex: it takes the keys.
			tabIndex={0}
		>
			<header className={css.head}>
				<strong>
					{about.pull === undefined ? "" : `#${about.pull.number} `}
					{about.title}
				</strong>
				{about.pull?.author === undefined ? null : <span>{about.pull.author}</span>}
				{(about.pull?.checks ?? "") === "" ? null : (
					<span className={css.checks} data-checks={about.pull!.checks}>
						{CHECKS[about.pull!.checks as keyof typeof CHECKS] ?? "●"} {t("checks")}
					</span>
				)}
				<span>{t("seen", seenCount, count)}</span>
				<span aria-live="polite" className={css.busy}>
					{known.link === "connecting" ? t("connecting") : progress}
				</span>
				<button onClick={() => setSplit(!split)} type="button">
					{t(split ? "unified" : "sideBySide")}
				</button>
				<button
					aria-expanded={typed === "|"}
					aria-haspopup="menu"
					onClick={() => setTyped(typed === "|" ? "" : "|")}
					type="button"
				>
					{t("path")}: {t(`at_${place.hidden ? "hidden" : place.at}`)} ▾
				</button>
			</header>
			{typed === "|" ? <PathMenu at={place.at} hidden={place.hidden} onRun={pathChosen} split={split} /> : null}
			{where === "top" ? band : null}
			<div className={css.body}>
				{where === "left" ? (
					<>
						<div className={css.side} style={{ inlineSize: width } as CSSProperties}>
							<Tree {...treeProps} />
						</div>
						<Grip label={t("width")} onWidth={setWidth} />
					</>
				) : null}
				{where === "sidebar" && slot !== undefined
					? createPortal(
							<div className={`${css.look} ${css.railPath}`}>
								<Tree {...treeProps} />
							</div>,
							slot,
						)
					: null}
				<main className={css.main}>
					{here === undefined ? null : <Above here={here} nav={now} onRun={run} outline={outline} />}
					{now.say === "" ? null : <output className={css.say}>{now.say}</output>}
					{here === undefined ? (
						<Overview
							about={about}
							empty={count === 0}
							onScope={(scope) => void client.ask("scope", { scope }).catch(() => {})}
							onStart={() => run("nextStop", 1)}
						/>
					) : (
						<div className={css.stage}>
							<Reading
								files={files}
								focused={treeCursor === undefined && peek === undefined}
								jumped={`${moves} ${lines.length}`}
								label={t("code")}
								onCursor={(to) => {
									setAnchor(undefined);
									setTreeCursor(undefined);
									setPeek(undefined);
									go(to);
								}}
								onDrag={(to) => {
									setAnchor(anchor ?? row);
									go(toRow(now, view(), to));
								}}
								onNav={moved}
								onShown={onShown}
								outline={outline}
								read={read}
								ref={code}
								seen={seen}
								selected={selected}
							/>
							{peek === undefined ? null : (
								<Window
									files={files}
									nav={peek.nav}
									onClose={() => setPeek(undefined)}
									onNav={(to) => setPeek({ ...peek, nav: to })}
									onOpen={() => {
										setPeek(undefined);
										go(opened(now, peek.nav, files));
									}}
									outline={outline}
									ref={window}
									seen={seen}
									top={peek.top}
								/>
							)}
						</div>
					)}
				</main>
			</div>
			{where === "bottom" ? band : null}
			<footer className={css.foot}>
				{FOOT.map(([command, keys]) => (
					<button key={command} onClick={() => run(command, undefined)} tabIndex={-1} type="button">
						<kbd>{keys}</kbd> {t(command)}
					</button>
				))}
				<span>
					<kbd>{"}"}</kbd> {t("or")} <kbd>{"{"}</kbd> {t("inAWindow")}
				</span>
				<kbd className={css.typed}>{typed}</kbd>
			</footer>
			{help ? <KeyPage onClose={() => setHelp(false)} /> : null}
			{known.link === "ended" || known.link === "moved" ? (
				<div className={css.over} role="alert">
					<p>{known.link === "moved" ? t("moved") : problem}</p>
					{openAgain}
				</div>
			) : null}
		</div>
	);
}

const CHECKS = { SUCCESS: "✓", FAILURE: "✗", ERROR: "✗" } as const;

const FOOT = [
	["nextStop", "]s"],
	["into", "]]"],
	["out", "[["],
	["back", "ctrl+o"],
	["tree", "tab"],
	["keys", "?"],
] as const satisfies readonly (readonly [Command, string])[];

type AboveProps = {
	readonly outline: NonNullable<ReturnType<ReviewClient["known"]>["outline"]>;
	readonly nav: Nav;
	readonly here: Spot;
	readonly onRun: (command: Command, count: number | undefined) => void;
};

/** The line above the code: the way here, and the change before and after this one. */
function Above({ outline, nav, here, onRun }: AboveProps) {
	const { t } = useMessages(messages);
	const at = stopAt(outline, here);
	const [before, after] = [beside({ outline }, nav.here, -1), beside({ outline }, nav.here, 1)];
	return (
		<div className={css.above}>
			<span className={css.route}>
				{here.node === undefined ? null : here.route.slice(0, -1).map((id) => `${nameOf(outline, id)} › `)}
				<strong>{here.node === undefined ? here.file : nameOf(outline, here.node)}</strong>
			</span>
			{here.node === undefined ? null : <span className={css.file}>{fileName(here.file)}</span>}
			<span>{at < 0 ? t("unchanged") : t("position", at + 1, outline.stops.length)}</span>
			{before === undefined ? null : (
				<button onClick={() => onRun("previousStop", 1)} tabIndex={-1} type="button">
					<kbd>[s</kbd> {stopName(outline, before)}
				</button>
			)}
			{after === undefined ? null : (
				<button onClick={() => onRun("nextStop", 1)} tabIndex={-1} type="button">
					<kbd>]s</kbd> <b>{stopName(outline, after)}</b> {howNext(outline, here, after)}
				</button>
			)}
		</div>
	);
}

/** Drags the edge of the panel before it. */
function Grip({ label, onWidth }: { readonly label: string; readonly onWidth: (width: number) => void }) {
	const move = (event: PointerEvent<HTMLElement>) => {
		if (!event.currentTarget.hasPointerCapture(event.pointerId)) return;
		const panel = event.currentTarget.previousElementSibling!.getBoundingClientRect();
		onWidth(Math.round(Math.min(Math.max(event.clientX - panel.left, WIDTHS.least), WIDTHS.most)));
	};
	return (
		<div
			aria-hidden
			className={css.grip}
			onPointerDown={(event) => event.currentTarget.setPointerCapture(event.pointerId)}
			onPointerMove={move}
			title={label}
		/>
	);
}

function textOf(rows: readonly Row[], lines: readonly CodeLine[], side: Side): string {
	return rows
		.flatMap((row) =>
			row.kind === "fold"
				? lines.slice(row.from, row.to).map(({ t }) => t)
				: [lines[lineOfRow(row, lines, side).index]!.t],
		)
		.join("\n");
}

/** Where they left the review, when that is still in it. */
function kept(
	outline: AboveProps["outline"],
	place: { readonly node?: string; readonly file?: string; readonly side?: Side; readonly line?: number } | undefined,
): Spot | undefined {
	if (place?.file === undefined || place.line === undefined || place.side === undefined) return undefined;
	const at = { side: place.side, line: place.line };
	if (place.node === undefined)
		return outline.files.some(({ path }) => path === place.file)
			? { ...atFile(outline, place.file), ...at }
			: undefined;
	const path = outline.paths.findIndex(({ rows }) => rows.some(({ node }) => node === place.node));
	const index = outline.paths[path]?.rows.findIndex(({ node }) => node === place.node) ?? -1;
	const spot = atRow(outline, path, index);
	if (spot === undefined) return undefined;
	const { on: _, ...rest } = spot;
	return { ...rest, ...at };
}
