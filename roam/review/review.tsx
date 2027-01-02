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
import type { CodeLine, Commits, Finding, Kind, Note, Side } from "../trail/review-messages.ts";
import { Listening, useAsking } from "./agent.tsx";
import { AiSection } from "./ai-section.tsx";
import { amongBlocks, blockAt, blocksOf, isMarkdown, linesOfBlocks } from "./blocks.ts";
import { type AskedAbout, Chat, useSuggestions } from "./chat.tsx";
import { LIBRARY, type ReviewClient } from "./client.ts";
import type { Chip, CodeHandle } from "./code.tsx";
import { CommitsSection, sizeOfRun } from "./commits.tsx";
import { type Findable, nextFound } from "./find.ts";
import { Finder, SearchBar } from "./finder.tsx";
import { InCode, type Open, placed } from "./in-code.tsx";
import { useKept } from "./kept.ts";
import { KeyPage } from "./key-page.tsx";
import { type Command, KEYS, PEEKS, press } from "./keys.ts";
import { useLookup } from "./lookup.tsx";
import { messages } from "./messages.ts";
import {
	atFile,
	atNode,
	atRow,
	fileName,
	hunksOf,
	nameOf,
	type Spot,
	seenOf,
	stopAt,
	stopName,
	stopSeen,
} from "./model.ts";
import { beside, goTo, howNext, type Nav, renewed, START } from "./moves.ts";
import { Overview } from "./overview.tsx";
import { PathMenu, PLACES, usePathPlace } from "./path-place.tsx";
import { useRailSlot } from "./rail-slot.ts";
import { Reading, useReading } from "./reading.tsx";
import { Rendered } from "./rendered.tsx";
import css from "./review.module.css";
import { hunkAt, isInside, lineOfRow, type Row, rowOfLine } from "./rows.ts";
import { CommentsSection, firstWords, type SectionHandle, ThreadsSection } from "./section.tsx";
import { useSections } from "./sections.ts";
import { prefill } from "./talk.tsx";
import { indexOf, toRow, travel, type View } from "./travel.ts";
import { Band, Tree, type TreeProps } from "./tree.tsx";
import { itemAt, type TreeItem, treeOf } from "./tree-rows.ts";
import { opened, Window, type WindowHandle } from "./window.tsx";
import { atLine, countsOf, type Lines, lastOf, linesOf, nextSaid, placeName, saidAt, waitsOnYou } from "./writing.ts";

/** How long lines stay on screen before they count as seen. */
const SEEN_MS = 400;
const KEEP_MS = 1_000;
/** As high as the window is drawn. */
const WINDOW = 264;
const NO_LINES: readonly CodeLine[] = [];
const WIDTHS = { least: 160, most: 640 };
const NONE: ReadonlySet<number> = new Set();
const inside = (line: number | undefined, from: number, to: number) => line !== undefined && line >= from && line <= to;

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
	/** It shows beside the chat of the session it is of. */
	readonly beside?: boolean;
};

/** A review on screen: its call tree, its code, and the keys that move through both. */
export function Review({ client, thing, onAgain, beside: besideChat = false }: ReviewProps) {
	const { t } = useMessages(messages);
	const known = useSyncExternalStore(client.subscribe, client.known);
	const { outline, marks, files, about, commits, threads, drafts, notes, facts, ai, settings } = known;
	const [nav, setNav] = useState<Nav>(START);
	const [shown, setShown] = useState(outline);
	const split = settings?.layout === "side-by-side";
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
	const [section, setSection] = useSections(thing);
	const [open, setOpen] = useState<Open>();
	const [chat, setChat] = useState<{ readonly about?: AskedAbout }>();
	const [source, setSource] = useState(false);
	const [query, setQuery] = useState("");
	const [looking, setLooking] = useState<"text" | "name">();
	const inSection = useRef<SectionHandle>(null);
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
	const { now, here, node, lines, rows } = read;
	const canRead = here !== undefined && node === undefined && isMarkdown(here.file) && lines.length > 0;
	const isRendered = canRead && !source;
	const blocks = useMemo(() => (isRendered ? blocksOf(lines) : []), [isRendered, lines]);
	const row = isRendered ? blockAt(blocks, here) : read.row;
	const items = useMemo(() => (outline === undefined ? [] : treeOf(outline, tree)), [outline, tree]);
	const selected = anchor === undefined ? undefined : ([Math.min(anchor, row), Math.max(anchor, row)] as const);
	const ground = outline === undefined ? undefined : { outline, files, seen };
	const view = (): View => ({
		lines,
		rows,
		row: read.row,
		split,
		screen: (isRendered ? undefined : code.current?.shown()) ?? [read.row, read.row],
	});
	/** The selected lines, or the cursor's. */
	const pickedLines = () => {
		const [first, last] = selected ?? [row, row];
		if (isRendered) return linesOfBlocks(blocks.slice(first, last + 1));
		return linesOf(rows.slice(first, last + 1), lines, split && here !== undefined ? here.side : "head");
	};
	const pickedText = () => {
		const [first, last] = selected ?? [row, row];
		if (isRendered)
			return blocks
				.slice(first, last + 1)
				.map(({ block }) => block.source.trimEnd())
				.join("\n\n");
		return textOf(rows.slice(first, last + 1), lines, here?.side ?? "head");
	};
	const toBlock = (to: number, from = now): Nav => {
		const one = blocks[to];
		if (one === undefined || from.here === undefined) return from;
		return { ...from, say: "", here: { ...from.here, side: one.side, line: one.line, at: 0 } };
	};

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
			setSection("code");
		}
		setNav(to);
	};
	/** Shows where a move leads in the window, under the line, and leaves the review where it is. */
	const openWindow = (to: Nav) => {
		const from = code.current?.below(row);
		if (to.here === undefined || to.back === now.back || from === undefined) {
			return setNav({ ...now, say: to.say === "" ? t("nothingThere") : to.say });
		}
		const under = from.end + WINDOW <= from.height;
		const top = under ? from.end : Math.max(0, Math.min(from.end - from.row, from.height) - WINDOW);
		if (now.say !== "") setNav({ ...now, say: "" });
		setPeek({ nav: { ...to, back: [now.here], forward: [] }, top });
	};
	const moved = (to: Nav, inWindow: boolean) => (inWindow ? openWindow(to) : go(to));

	const lookup = useLookup({
		client,
		outline,
		read,
		code,
		onSay: (say) => setNav((nav) => ({ ...nav, say })),
		onShow: moved,
	});

	/** What is said on the cursor's line. */
	const said = saidAt(threads, drafts, ai, here?.file ?? "", side ?? "head", line);
	const showing = open?.lines.path === here?.file ? placed(open, lines) : undefined;
	const close = () => {
		setOpen(undefined);
		setAnchor(undefined);
		root.current?.focus({ preventScroll: true });
	};
	const toggleSplit = () =>
		void client
			.change({ layout: split ? "unified" : "side-by-side" })
			.catch((error: Error) => setNav((nav) => ({ ...nav, say: error.message })));
	const asked = (method: "undraft" | "resolve", params: object) =>
		void client.ask(method, params).catch((error: Error) => setNav((nav) => ({ ...nav, say: error.message })));
	/** Opens what is said on a line, the cursor's unless it is another. */
	const talk = (start: Pick<Open, "replying" | "editing"> = {}, on = { side: side!, line: line! }) => {
		if (here === undefined) return;
		const all = Object.values(saidAt(threads, drafts, ai, here.file, on.side, on.line));
		if (all.some((some) => some.length > 0)) return setOpen({ lines: { path: here.file, ...on }, ...start });
		const [note] = notesOn(on.side, on.line);
		if (note !== undefined) openNote(note);
	};
	const notesOn = (of: Side, line: number | undefined) =>
		notes?.filter((one) => one.path === here?.file && one.side === of && lastOf(one) === line) ?? [];
	const openNote = ({ id, path, side, line, endLine }: Note) =>
		setOpen({ lines: { path, side, line, ...(endLine === undefined ? {} : { endLine }) }, noting: id });
	const writeNote = () => {
		if (here === undefined || side === undefined) return;
		if (here.file.startsWith(LIBRARY)) return setNav({ ...now, say: t("inLibrary") });
		const on = pickedLines();
		const before = anchor === undefined && on !== undefined ? notesOn(on.side, lastOf(on))[0] : undefined;
		if (before !== undefined) return openNote(before);
		if (on !== undefined) setOpen({ lines: { path: here.file, ...on }, noting: "" });
	};
	/** To the next place in the file that has what is looked for. */
	const goFound = (way: 1 | -1) => {
		if (here === undefined || query === "") return;
		const found = nextFound(lines, { index: indexOf(lines, here), at: here.at }, query, way);
		if (found === undefined) return setNav({ ...now, say: t("notFound", query) });
		const one = lines[found.index]!;
		const spot = { side: one.n === undefined ? ("base" as const) : ("head" as const), line: (one.n ?? one.o)! };
		setNav({ ...now, say: "", here: { ...here, ...spot, at: found.at } });
		const fold = rowOfLine(rows, lines, spot.side, spot.line);
		if (rows[fold]?.kind === "fold") read.unfold(fold);
	};
	const stopLooking = () => {
		setLooking(undefined);
		root.current?.focus({ preventScroll: true });
	};
	const write = (kind: Kind, focus: boolean) => {
		if (here === undefined) return;
		if (here.file.startsWith(LIBRARY)) return setNav({ ...now, say: t("inLibrary") });
		const on = pickedLines();
		if (on === undefined) return;
		const text = lines.find((one) => (on.side === "head" ? one.n : one.o) === lastOf(on))?.t ?? "";
		setOpen({ lines: { path: here.file, ...on }, writing: { kind, text, focus } });
	};
	const chipsOf = (one: CodeLine, of: Side): readonly Chip[] => {
		const line = of === "head" ? one.n : one.o;
		if (here === undefined || line === undefined) return [];
		const on = saidAt(threads, drafts, ai, here.file, of, line);
		const go = () => talk({}, { side: of, line });
		return [
			...on.threads.map((thread): Chip => {
				const { author = "" } = thread.comments[0] ?? {};
				return {
					key: thread.id,
					text: t("said", author === threads?.viewer ? t("you") : author, thread.comments.length - 1),
					tone: thread.resolved === true ? "quiet" : waitsOnYou(thread, threads?.viewer ?? "") ? "them" : "you",
					go,
				};
			}),
			...on.drafts.map(({ id, kind }): Chip => ({ key: id, text: t("saidByYou", t(kind)), tone: "you", go })),
			...on.findings.map(({ id, kind }): Chip => ({ key: id, text: `◆ ${t(kind)}`, tone: "agent", go })),
			...on.asked.map(
				({ id, answer, failed }): Chip => ({
					key: id,
					text: `◆ ${t(answer === undefined && failed !== true ? "asking" : "asked")}`,
					tone: "agent",
					go,
				}),
			),
			...notesOn(of, line).map(
				(note): Chip => ({
					key: note.id,
					text: `✎ ${firstWords(note.body)}`,
					tone: "quiet",
					go: () => openNote(note),
				}),
			),
		];
	};
	/** Starts a comment with the agent's words, for the person to edit. */
	const writeWith = (lines: Lines, kind: Kind, text: string, finding?: string) => {
		prefill(client, { what: "new", lines, kind }, text);
		const numbered = files[lines.path]?.lines?.find(
			(one) => (lines.side === "head" ? one.n : one.o) === lastOf(lines),
		);
		setOpen({
			lines,
			writing: { kind, text: numbered?.t ?? "", focus: true, ...(finding === undefined ? {} : { finding }) },
		});
	};
	const editFinding = ({ id, path, line, endLine, kind, text, thread }: Finding) => {
		const on = thread === undefined ? undefined : threads?.threads.find((one) => one.id === thread);
		const at = on ?? { path, line, endLine };
		const spot = outline && at.line !== undefined ? atLine(outline, at) : undefined;
		if (spot === undefined || at.line === undefined) return;
		go(goTo(now, spot, files));
		setSection("code");
		const lines = {
			path: at.path,
			side: "head",
			line: at.line,
			...(endLine === undefined ? {} : { endLine }),
		} as const;
		if (on === undefined) return writeWith(lines, kind, text, id);
		prefill(client, { what: "reply", thread: on }, text);
		setOpen({ lines, replying: on.id });
	};
	/** Opens the chat beside the review, with the selected lines, unless the review is beside it already. */
	const openChat = () => {
		if (besideChat) return;
		if (ai?.blocked !== undefined) return setSection("ai");
		const on = selected === undefined ? undefined : pickedLines();
		const about =
			on === undefined || here === undefined || outline === undefined
				? undefined
				: {
						name: placeName(outline, { path: here.file, ...on }),
						path: here.file,
						...on,
						code: pickedText(),
					};
		setChat(about === undefined ? {} : { about });
	};
	useSuggestions(client, editFinding);
	const drawing = useAsking(client);
	const draw = () => {
		const item = treeCursor === undefined ? undefined : items[treeCursor];
		const path = outline?.paths[item !== undefined && "path" in item ? item.path : (here?.path ?? -1)];
		if (path === undefined) return setNav({ ...now, say: t("noPathHere") });
		if (ai?.blocked !== undefined) return setSection("ai");
		drawing.ask({ kind: "draw", route: path.id }, () => (besideChat ? undefined : setChat({})));
	};
	const openRow =
		showing === undefined
			? -1
			: isRendered
				? blockAt(blocks, { side: showing.lines.side, line: lastOf(showing.lines) })
				: rowOfLine(rows, lines, showing.lines.side, lastOf(showing.lines));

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

	const showCommits = (run?: Commits["run"]) =>
		void client
			.ask("commits", run ?? {})
			.then(() => {
				setNav(START);
				setSection("code");
			})
			.catch((error: Error) => setNav((nav) => ({ ...nav, say: error.message })));

	const toggleSince = () => {
		if (commits === undefined) return;
		const { commits: all, since, run: of } = commits;
		if (of !== undefined) return showCommits();
		if (since === undefined) return setNav({ ...now, say: t("noReviewBefore") });
		if (since === 0) return setNav({ ...now, say: t("nothingSince") });
		showCommits({ first: all.at(-since)!.id, last: all.at(-1)!.id });
	};

	const goNamed = ({ node, file }: Findable) => {
		stopLooking();
		if (outline === undefined) return;
		const on = outline.paths.findIndex(({ rows }) =>
			rows.some((row) => row.node === node || row.chain?.includes(node ?? "") === true),
		);
		const spot = node === undefined ? atFile(outline, file) : atNode(outline, node, on);
		go(goTo(now, spot, files));
		setSection("code");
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
		if (command === "chat") return chat === undefined ? openChat() : setChat(undefined);
		if (command === "threads" || command === "comments" || command === "ai" || command === "commits") {
			if (command === "commits" && commits === undefined) return;
			if (command === "threads" && about?.pull === undefined) return;
			setPeek(undefined);
			return setSection(section === command ? "code" : command);
		}
		if (command === "draw" && section === "code") return draw();
		if (command === "find" && ground !== undefined) return setLooking("name");
		if (command === "sinceReview") return toggleSince();
		if (command === "allCommits") return commits?.run === undefined ? undefined : showCommits();
		if (section !== "code" && treeCursor === undefined) {
			if (inSection.current?.run(command) === true) return;
			if (command === "escape") return setSection("code");
			if (KEYS[command].group !== "move" && command !== "split" && command !== "tree") return;
		}
		if (peek !== undefined) return window.current?.run(command, count);
		if (section === "code" && treeCursor === undefined && !isRendered && lookup.run(command)) return;
		if (command === "split") return toggleSplit();
		if (inTree(command) || ground === undefined) return;
		if (command === "tree") {
			if (place.hidden) place.hide();
			const at = itemAt(ground.outline, items, here);
			return setTreeCursor(at < 0 ? items.findIndex(({ kind }) => kind !== "files") : at);
		}
		if (command === "nextSaid" || command === "previousSaid") {
			const from = here && { path: here.file, line: here.line };
			const to = nextSaid(ground.outline, threads, drafts, from, command === "nextSaid" ? 1 : -1);
			const spot = to && atLine(ground.outline, to);
			return spot === undefined ? setNav({ ...now, say: t("nothingSaid") }) : go(goTo(now, spot, files));
		}
		if (command === "search") return here === undefined ? undefined : setLooking("text");
		if (command === "nextFound" || command === "previousFound") return goFound(command === "nextFound" ? 1 : -1);
		if (isRendered) {
			const to = amongBlocks(command, count, blocks, row, code.current?.shown() ?? [row, row]);
			if (to !== undefined) return go(toBlock(to));
			if (KEYS[command].group === "cursor" && command !== "center") return;
		}
		const inWindow = PEEKS[command];
		const to = travel(inWindow ?? command, count, now, ground, view());
		if (to !== undefined) return inWindow === undefined ? go(to) : openWindow(to);
		if (here === undefined) return;
		switch (command) {
			case "center":
				return code.current?.center(row);
			case "source":
				if (!canRead) return;
				setAnchor(undefined);
				return setSource(!source);
			case "note":
				return writeNote();
			case "fold":
				return read.fold();
			case "open":
				if (!isRendered && rows[row]?.kind === "fold") return read.unfold(row);
				return showing === undefined ? talk() : close();
			case "unfold":
				return read.unfold(row);
			case "ask":
			case "comment":
				return write("blocking", true);
			case "commentQuestion":
				return write("question", true);
			case "commentNit":
				return write("nit", true);
			case "reply":
				return said.threads.length === 0 ? undefined : talk({ replying: said.threads[0]!.id });
			case "edit":
				return said.drafts.length === 0 ? undefined : talk({ editing: said.drafts[0]!.id });
			case "drop":
				return said.drafts.length === 0 ? undefined : asked("undraft", { ids: [said.drafts[0]!.id] });
			case "resolve": {
				const on = said.threads[0];
				return on && asked("resolve", { thread: on.id, resolved: on.resolved !== true });
			}
			case "select":
				return setAnchor(anchor === undefined ? row : undefined);
			case "copy": {
				void navigator.clipboard?.writeText(pickedText());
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
				return showing === undefined ? setAnchor(undefined) : close();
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
		if (document.visibilityState !== "visible" || settings?.seenOnScroll === false) return;
		if (looked.current.lines !== lines) looked.current = { lines, at: new Set() };
		if (isRendered) {
			const shown = blocks.slice(first, last + 1);
			lines.forEach(({ k, o, n, t }, i) => {
				const [of, line] = k === "del" ? ["base", o!] : ["head", n!];
				const isShown = shown.some(({ side, from, to }) => side === of && line >= from && line <= to);
				// An empty line is in no block.
				if (isShown || t.trim() === "") looked.current.at.add(i);
			});
		}
		for (const one of isRendered ? [] : rows.slice(first, last + 1)) {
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
	const lookTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
	/** A button can go away with its click, and the keys must keep working. */
	const keepFocus = (event: MouseEvent) => {
		if ((event.target as Element).closest("button") === null) return;
		event.preventDefault();
		if ((event.target as Element).closest("[data-keep]") !== null) return;
		root.current?.focus({ preventScroll: true });
	};

	const onShown = useCallback((first: number, last: number) => {
		clearTimeout(lookTimer.current);
		lookTimer.current = setTimeout(() => look(first, last), SEEN_MS);
	}, []);
	useEffect(() => () => clearTimeout(lookTimer.current), []);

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

	const under =
		showing === undefined
			? undefined
			: {
					row: openRow,
					what: (
						<InCode
							client={client}
							onChat={openChat}
							onClose={close}
							onOpen={(to) => {
								setOpen(to);
								setAnchor(undefined);
								if (to.writing === undefined) root.current?.focus({ preventScroll: true });
							}}
							onWrite={writeWith}
							open={showing}
							pull={about.pull}
						/>
					),
				};

	const counts = countsOf(threads, drafts, ai);
	const Section = {
		ai: AiSection,
		threads: ThreadsSection,
		comments: CommentsSection,
		commits: CommitsSection,
		code: undefined,
	}[section];

	return (
		// biome-ignore lint/a11y/noStaticElementInteractions: the keys are for everything in the review.
		<div
			className={`${css.look} ${css.review}`}
			data-tint={settings?.tint === true ? "" : undefined}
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
				{canRead && section === "code" ? (
					<button onClick={() => run("source", undefined)} type="button">
						{t(source ? "asRead" : "asSource")} <kbd>p</kbd>
					</button>
				) : null}
				{section === "code" ? (
					<button onClick={toggleSplit} type="button">
						{t(split ? "unified" : "sideBySide")}
					</button>
				) : (
					<button onClick={() => setSection("code")} type="button">
						{t("backToCode")} <kbd>esc</kbd>
					</button>
				)}
				{commits?.run === undefined ? null : (
					<button data-run="" onClick={() => showCommits()} title={t("allCommits")} type="button">
						{t("someCommits", sizeOfRun(commits), commits.commits.length)} ×
					</button>
				)}
				{commits === undefined ? null : (
					<button aria-pressed={section === "commits"} onClick={() => run("commits", undefined)} type="button">
						{t("commitsCount", commits.commits.length)}
					</button>
				)}
				{about.pull === undefined || slot !== undefined ? null : (
					<button aria-pressed={section === "threads"} onClick={() => run("threads", undefined)} type="button">
						{t("threadsCount", counts.waiting)}
					</button>
				)}
				<button
					aria-expanded={typed === "|"}
					aria-haspopup="menu"
					onClick={() => setTyped(typed === "|" ? "" : "|")}
					type="button"
				>
					{t("path")}: {t(`at_${place.hidden ? "hidden" : place.at}`)} ▾
				</button>
				{slot !== undefined || ai === undefined ? null : (
					<button aria-pressed={section === "ai"} onClick={() => run("ai", undefined)} type="button">
						{t("aiCount", counts.suggested)}
					</button>
				)}
				{besideChat || ai === undefined ? null : (
					<button aria-pressed={chat !== undefined} onClick={() => run("chat", undefined)} type="button">
						<span className={css.agent}>◆</span> {t(chat === undefined ? "openChat" : "closeChat")}
					</button>
				)}
				{section === "comments" ? null : (
					<button data-main="" onClick={() => setSection("comments")} type="button">
						{t(about.pull === undefined ? "commentsCount" : "sendReview", counts.drafts)}
					</button>
				)}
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
					{Section === undefined ? null : (
						<Section
							client={client}
							key={section}
							onChat={openChat}
							onCommits={showCommits}
							onEdit={editFinding}
							onKeys={() => root.current?.focus({ preventScroll: true })}
							onNew={() => {
								const to = here === undefined ? travel("nextStop", 1, now, ground!, view())! : now;
								setSection("code");
								setNav({ ...to, say: t("pickLines") });
							}}
							onShow={(spot) => {
								go(goTo(now, spot, files));
								setSection("code");
							}}
							outline={outline}
							ref={inSection}
						/>
					)}
					{here === undefined || Section !== undefined ? null : (
						<Above here={here} nav={now} onRun={run} outline={outline} />
					)}
					{now.say === "" || Section !== undefined ? null : <output className={css.say}>{now.say}</output>}
					{drawing.notice}
					{Section !== undefined ? null : here === undefined ? (
						<Overview
							about={about}
							ai={ai}
							client={client}
							empty={count === 0}
							facts={facts}
							onEntry={({ path, line, change }) => {
								const spot = atLine(outline, {
									path,
									line: line!,
									side: change === "removed" ? "base" : "head",
								});
								if (spot !== undefined) go(goTo(now, spot, files));
							}}
							notes={notes ?? []}
							onNote={(note) => {
								const spot = atLine(outline, { ...note, line: lastOf(note) });
								if (spot === undefined) return;
								go(goTo(now, spot, files));
								openNote(note);
							}}
							onKeys={() => root.current?.focus({ preventScroll: true })}
							onScope={(scope) => void client.ask("scope", { scope }).catch(() => {})}
							onStart={() => run("nextStop", 1)}
						/>
					) : (
						<div className={css.stage}>
							{isRendered ? (
								<Rendered
									blocks={blocks}
									chipsOf={({ side, from, to }) =>
										lines
											.filter((one) => inside(side === "head" ? one.n : one.o, from, to))
											.flatMap((one) => chipsOf(one, side))
									}
									client={client}
									cursor={row}
									focused={treeCursor === undefined && peek === undefined}
									jumped={`${moves} ${lines.length}`}
									key={here.file}
									label={t("code")}
									onCursor={(to) => {
										setAnchor(undefined);
										setTreeCursor(undefined);
										setPeek(undefined);
										go(toBlock(to));
									}}
									onShown={onShown}
									path={here.file}
									ref={code}
									selected={selected}
									under={under}
								/>
							) : (
								<Reading
									chipsOf={chipsOf}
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
									onSelected={() => write("blocking", false)}
									onShown={onShown}
									outline={outline}
									read={read}
									query={query}
									ref={code}
									seen={seen}
									selected={selected}
									under={under}
								/>
							)}
							{lookup.card}
							{peek === undefined ? null : (
								<Window
									client={client}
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
				{chat === undefined ? null : (
					<Chat
						asked={chat}
						client={client}
						name={about.pull === undefined ? t("chatAboutChanges") : t("chatAbout", about.pull.number)}
						onBack={() => root.current?.focus({ preventScroll: true })}
						onClose={() => {
							setChat(undefined);
							root.current?.focus({ preventScroll: true });
						}}
					/>
				)}
			</div>
			{where === "bottom" ? band : null}
			{looking === "text" ? (
				<SearchBar
					onClose={() => {
						setQuery("");
						stopLooking();
					}}
					onGo={() => {
						goFound(1);
						stopLooking();
					}}
					onQuery={setQuery}
					query={query}
				/>
			) : null}
			{looking === "name" ? <Finder onClose={stopLooking} onPick={goNamed} outline={outline} /> : null}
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
			<Listening client={client} />
			{help ? (
				<KeyPage
					groups={{
						move: t("groupMove"),
						window: t("groupWindow"),
						cursor: t("groupCursor"),
						view: t("groupView"),
						line: t("groupLine"),
						write: t("groupWrite"),
					}}
					keys={KEYS}
					onClose={() => setHelp(false)}
				/>
			) : null}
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
					<kbd>]s</kbd> <b>{stopName(outline, after)}</b>{" "}
					<span className={css.more}>{howNext(outline, here, after)}</span>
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
