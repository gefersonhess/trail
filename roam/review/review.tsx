import { useMessages } from "@earendil-works/pi-roam/v1/web";
import {
	type KeyboardEvent,
	type ReactNode,
	useCallback,
	useEffect,
	useEffectEvent,
	useMemo,
	useRef,
	useState,
	useSyncExternalStore,
} from "react";
import type { CodeLine, Side } from "../trail/review-messages.ts";
import type { ReviewClient } from "./client.ts";
import { Code, type CodeHandle, type Hint } from "./code.tsx";
import { KeyPage } from "./key-page.tsx";
import { type Command, press } from "./keys.ts";
import { messages } from "./messages.ts";
import {
	atFile,
	atRow,
	type Files,
	fileName,
	hunksOf,
	landed,
	nameOf,
	nodeOf,
	type Spot,
	seenOf,
	stopAt,
	stopName,
	stopSeen,
} from "./model.ts";
import {
	again,
	beside,
	callsOn,
	goTo,
	howNext,
	into,
	type Nav,
	out,
	renewed,
	START,
	step,
	unseen,
	ways,
} from "./moves.ts";
import { Overview } from "./overview.tsx";
import { type Mark, words } from "./pieces.ts";
import css from "./review.module.css";
import { hunkAt, isInside, lineOfRow, nextChange, type Row, rowOfLine, rowsOf } from "./rows.ts";
import { Tree } from "./tree.tsx";
import { itemAt, type TreeItem, treeOf } from "./tree-rows.ts";

/** How long lines stay on screen before they count as seen. */
const SEEN_MS = 400;
const KEEP_MS = 1_000;
const NO_LINES: readonly CodeLine[] = [];
const NONE: ReadonlySet<number> = new Set();

const toggled = (set: ReadonlySet<number>, one: number): ReadonlySet<number> => {
	const now = new Set(set);
	if (!now.delete(one)) now.add(one);
	return now;
};

/** A review on screen: its call tree, its code, and the keys that move through both. */
export function Review({ client, onAgain }: { readonly client: ReviewClient; readonly onAgain: () => void }) {
	const { t } = useMessages(messages);
	const known = useSyncExternalStore(client.subscribe, client.known);
	const { outline, marks, files, about } = known;
	const [nav, setNav] = useState<Nav>(START);
	const [shown, setShown] = useState(outline);
	const [split, setSplit] = useState(false);
	const [folded, setFolded] = useState(false);
	const [whole, setWhole] = useState(false);
	const [open, setOpen] = useState(NONE);
	const [anchor, setAnchor] = useState<number>();
	const [typed, setTyped] = useState("");
	const [moves, setMoves] = useState(0);
	const [treeCursor, setTreeCursor] = useState<number>();
	const [tree, setTree] = useState({ folded: NONE, whole: NONE });
	const [help, setHelp] = useState(false);
	const root = useRef<HTMLDivElement>(null);
	const code = useRef<CodeHandle>(null);

	if (outline !== shown) {
		setShown(outline);
		setOpen(NONE);
		setAnchor(undefined);
		setTreeCursor(undefined);
		if (outline !== undefined && shown !== undefined) setNav(renewed(nav, shown, outline));
		else if (outline !== undefined) setNav({ ...START, here: kept(outline, marks?.place) });
	}

	const seen = useMemo(() => seenOf(marks), [marks]);
	const here = nav.here === undefined ? undefined : landed(nav.here, files);
	const now: Nav = { ...nav, here };
	const file = here === undefined ? undefined : files[here.file];
	const node = outline === undefined ? undefined : nodeOf(outline, here?.node);
	const lines = file?.lines ?? NO_LINES;
	// A file of its own starts with its unchanged lines folded away, a function with its file around it.
	const folds = node === undefined ? !whole : folded;
	const rows = useMemo(() => rowsOf(lines, { node, split, folded: folds, open }), [lines, node, split, folds, open]);
	const row = here === undefined ? -1 : Math.max(0, rowOfLine(rows, lines, here.side, here.line));
	const items = useMemo(() => (outline === undefined ? [] : treeOf(outline, tree)), [outline, tree]);
	const ground = outline === undefined ? undefined : { outline, files, seen };

	const path = here?.file;
	useEffect(() => {
		if (path !== undefined && outline !== undefined) client.want(path);
	}, [client, path, outline]);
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
		if (to.here !== undefined && (to.here.file !== here?.file || to.here.node !== here?.node)) {
			setOpen(NONE);
			setWhole(false);
		}
		if (to.back !== nav.back || to.forward !== nav.forward) setMoves(moves + 1);
		setAnchor(undefined);
		setNav(to);
	};
	const textAt = (spot: Spot) => lines[indexOf(lines, spot)]?.t ?? "";
	const along = (to: number) => here !== undefined && setNav({ ...now, here: { ...here, at: to } });
	const toRow = (to: number, on: Side = here?.side ?? "head", column?: number) => {
		const next = rows[Math.min(Math.max(to, 0), rows.length - 1)];
		if (next === undefined || here === undefined) return;
		const { side, line } = lineOfRow(next, lines, split ? on : "head");
		setNav({ ...now, say: "", here: { ...here, side, line, at: column ?? here.at } });
	};
	/** Moves from the cursor, or from what is on screen when the mouse scrolled away from it. */
	const byRows = (count: number) => {
		const [first, last] = code.current?.shown() ?? [row, row];
		toRow(Math.min(Math.max(row, first), last) + count);
	};
	const page = () => {
		const [first, last] = code.current?.shown() ?? [0, 0];
		return Math.max(2, last - first + 1);
	};
	const mark = (hunks: readonly string[]) => client.mark(hunks, !hunks.every((id) => seen.has(id)));
	const pick = (item: TreeItem) => {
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
				if (spot !== undefined) go(goTo(now, spot, files));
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
		else if (command === "unfold" || command === "right") pick(items[treeCursor]!);
		else if (command === "escape" || command === "tree" || command === "left") setTreeCursor(undefined);
		else return false;
		return true;
	};

	const run = (command: Command, count: number | undefined) => {
		if (help) {
			setHelp(false);
			if (command === "escape" || command === "keys") return;
		}
		if (inTree(command)) return;
		if (command === "keys") return setHelp(true);
		if (command === "split") return setSplit(!split);
		if (ground === undefined) return;
		const n = count ?? 1;
		switch (command) {
			case "nextStop":
			case "previousStop": {
				let to = now;
				for (let i = 0; i < n; i++) to = step(to, ground, command === "nextStop" ? 1 : -1);
				return go(to);
			}
			case "nextUnseen":
				return go(unseen(now, ground));
			case "into":
				return go(into(now, ground, n));
			case "out":
				return go(out(now, ground, n));
			case "back":
			case "forward":
				return go(again(now, command));
			case "overview":
				return go(goTo(now, undefined, files));
			case "tree": {
				const at = itemAt(ground.outline, items, here);
				return setTreeCursor(at < 0 ? items.findIndex(({ kind }) => kind !== "files") : at);
			}
		}
		if (here === undefined) return;
		const text = textAt(here);
		switch (command) {
			case "nextChange":
			case "previousChange": {
				const way = command === "nextChange" ? 1 : -1;
				const found = nextChange(rows, lines, row, way);
				if (found >= 0) return toRow(found, here.side, 0);
				const to = beside(ground, here, way);
				return to === undefined
					? go(step(now, ground, way))
					: go(onChange(step(now, ground, way), ground.outline, files, way));
			}
			case "down":
				return byRows(n);
			case "up":
				return byRows(-n);
			case "halfDown":
				return byRows(Math.floor(page() / 2) * n);
			case "halfUp":
				return byRows(-Math.floor(page() / 2) * n);
			case "pageDown":
				return byRows((page() - 2) * n);
			case "pageUp":
				return byRows(-(page() - 2) * n);
			case "top":
				return toRow(0);
			case "bottom":
				return toRow(count === undefined ? rows.length - 1 : rowOfLine(rows, lines, "head", count));
			case "center":
				return code.current?.center(row);
			case "left":
				if (split && here.at === 0 && here.side === "head" && pairOf(rows[row], "left"))
					return toRow(row, "base", 0);
				return along(Math.max(0, Math.min(here.at, text.length) - n));
			case "right":
				if (split && here.at >= text.length - 1 && here.side === "base") return toRow(row, "head", 0);
				return along(Math.min(Math.max(0, text.length - 1), here.at + n));
			case "word":
			case "wordEnd": {
				const to = words[command === "word" ? "next" : "end"](text, here.at);
				return to >= 0 ? along(to) : toRow(row + 1, here.side, 0);
			}
			case "wordBack": {
				const to = words.back(text, here.at);
				return to >= 0 ? along(to) : toRow(row - 1, here.side, Number.MAX_SAFE_INTEGER);
			}
			case "lineStart":
				return along(0);
			case "lineEnd":
				return along(Math.max(0, text.length - 1));
			case "fold":
				return node === undefined ? setWhole(!whole) : setFolded(!folded);
			case "unfold": {
				const fold = rows[row];
				if (fold?.kind === "fold") setOpen(toggled(open, fold.from));
				return;
			}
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
	const onShown = useCallback((first: number, last: number) => {
		clearTimeout(looking.current);
		looking.current = setTimeout(() => look(first, last), SEEN_MS);
	}, []);
	useEffect(() => () => clearTimeout(looking.current), []);

	const selected = anchor === undefined ? undefined : ([Math.min(anchor, row), Math.max(anchor, row)] as const);
	const calls = (one: CodeLine) =>
		here === undefined || one.n === undefined ? [] : callsOn(files, { ...here, side: "head", line: one.n });
	const marksOf = (one: CodeLine): readonly Mark[] =>
		calls(one).flatMap(({ at, end }) => (at < 0 ? [] : [{ from: at, to: end, as: "call" }]));
	const named = here?.node === undefined ? undefined : file?.names?.[here.node];
	const hintsOf = (one: CodeLine): readonly Hint[] => {
		if (outline === undefined || here === undefined) return [];
		const outward =
			named !== undefined &&
			(named.side === "head" ? one.n : one.o) === named.line &&
			!(named.side === "base" && one.k === "same")
				? ways(outline, here).map((id, i) => ({
						keys: `${i === 0 ? "" : i + 1}[[`,
						name: nameOf(outline, id),
						go: () => run("out", i + 1),
					}))
				: [];
		const inward = calls(one).map(({ to }, i) => ({
			keys: `${i === 0 ? "" : i + 1}]]`,
			name: nameOf(outline, to),
			go: () => go(into({ ...now, here: { ...here, side: "head", line: one.n! } }, { outline, files, seen }, i + 1)),
		}));
		return [...outward, ...inward];
	};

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
			<div className={css.review} ref={root} tabIndex={0}>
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
	let body: ReactNode;
	if (here === undefined) {
		body = (
			<Overview
				about={about}
				empty={count === 0}
				onScope={(scope) => void client.ask("scope", { scope }).catch(() => {})}
				onStart={() => run("nextStop", 1)}
			/>
		);
	} else if (file?.error !== undefined) body = <p className={css.wait}>{file.error}</p>;
	else if (file?.lines === undefined) body = <p className={css.wait}>{t("reading")}</p>;
	else if (outline.files.find((one) => one.path === here.file)?.binary === true)
		body = <p className={css.wait}>{t("binary")}</p>;
	else {
		body = (
			<Code
				cursor={{ row, side: here.side, at: here.at }}
				focused={treeCursor === undefined}
				foldText={(hidden) => t("folded", hidden)}
				hintsOf={hintsOf}
				jumped={`${moves} ${lines.length}`}
				label={t("code")}
				lines={lines}
				marksOf={marksOf}
				onCursor={(to, side, at) => {
					setAnchor(undefined);
					setTreeCursor(undefined);
					toRow(to, side, at);
				}}
				onDrag={(to) => {
					setAnchor(anchor ?? row);
					toRow(to);
				}}
				onShown={onShown}
				onUnfold={(to) => {
					const fold = rows[to];
					if (fold?.kind === "fold") setOpen(toggled(open, fold.from));
				}}
				ref={code}
				rows={rows}
				selected={selected}
				split={split}
			/>
		);
	}

	return (
		// biome-ignore lint/a11y/noStaticElementInteractions: the keys are for everything in the review.
		<div
			className={css.review}
			onKeyDown={keydown}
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
				<button onClick={() => run("split", 1)} type="button">
					{t(split ? "unified" : "sideBySide")}
				</button>
			</header>
			<div className={css.body}>
				<div className={css.side}>
					<button
						aria-current={here === undefined ? "true" : undefined}
						className={css.item}
						onClick={() => run("overview", 1)}
						tabIndex={-1}
						type="button"
					>
						<span className={css.name}>{t("overview")}</span>
					</button>
					<Tree
						cursor={treeCursor}
						folded={tree.folded}
						here={here}
						items={items}
						onPick={pick}
						outline={outline}
						seen={seen}
						was={nav.was}
					/>
				</div>
				<main className={css.main}>
					{here === undefined ? null : <Above files={files} here={here} nav={now} onRun={run} outline={outline} />}
					{now.say === "" ? null : <output className={css.say}>{now.say}</output>}
					{body}
				</main>
			</div>
			<footer className={css.foot}>
				{FOOT.map(([command, keys]) => (
					<button key={command} onClick={() => run(command, undefined)} tabIndex={-1} type="button">
						<kbd>{keys}</kbd> {t(command)}
					</button>
				))}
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
	readonly files: Files;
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

const indexOf = (lines: readonly CodeLine[], { side, line }: Pick<Spot, "side" | "line">) =>
	lines.findIndex((one) => (side === "head" ? one.n : one.o) === line);

const pairOf = (row: Row | undefined, side: "left" | "right") => row?.kind === "pair" && row[side] !== undefined;

function textOf(rows: readonly Row[], lines: readonly CodeLine[], side: Side): string {
	return rows
		.flatMap((row) =>
			row.kind === "fold"
				? lines.slice(row.from, row.to).map(({ t }) => t)
				: [lines[lineOfRow(row, lines, side).index]!.t],
		)
		.join("\n");
}

/** The same move, landing on the first change of where it leads, or on the last one. */
function onChange(nav: Nav, outline: NonNullable<AboveProps["outline"]>, files: Files, way: 1 | -1): Nav {
	const { here } = nav;
	const lines = here === undefined ? undefined : files[here.file]?.lines;
	if (here === undefined || lines === undefined) return nav;
	const rows = rowsOf(lines, { node: nodeOf(outline, here.node), split: false, folded: false, open: NONE });
	const row = nextChange(rows, lines, way === 1 ? -1 : rows.length, way);
	if (row < 0) return nav;
	const { side, line } = lineOfRow(rows[row]!, lines);
	const { on: _, ...spot } = here;
	return { ...nav, here: { ...spot, side, line, at: 0 } };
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
