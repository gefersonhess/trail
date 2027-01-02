import {
	type CSSProperties,
	type MouseEvent,
	memo,
	type ReactNode,
	type Ref,
	useEffect,
	useEffectEvent,
	useImperativeHandle,
	useLayoutEffect,
	useRef,
	useState,
} from "react";
import type { CodeLine, Side } from "../trail/review-messages.ts";
import { type Mark, piecesOf } from "./pieces.ts";
import css from "./review.module.css";
import type { Row } from "./rows.ts";

/** Rows drawn above and below what shows, so a quick scroll meets code. */
const SPARE = 20;
/** Rows kept between the cursor and the edge. */
const MARGIN = 3;
/** Rows to draw before the page knows its own height. */
const UNMEASURED = 60;

/** What stands after a line: a key, and where it goes. */
export type Hint = { readonly keys: string; readonly name: string; readonly go: (inWindow: boolean) => void };

/** What is said about a line, in a few words. */
export type Chip = {
	readonly key: string;
	readonly text: string;
	readonly tone: "you" | "them" | "quiet" | "agent";
	readonly go: () => void;
};

export type CodeProps = {
	readonly lines: readonly CodeLine[];
	readonly rows: readonly Row[];
	readonly split: boolean;
	/** The cursor's row, the side it is on and its place in the line. */
	readonly cursor: { readonly row: number; readonly side: Side; readonly at: number };
	/** Whether the keys are for the code: the cursor shows then. */
	readonly focused: boolean;
	readonly selected: readonly [first: number, last: number] | undefined;
	/** Changes when the cursor went somewhere else, and not just along. */
	readonly jumped: unknown;
	/** What is marked in a line of the new version: its calls. */
	readonly marksOf: (line: CodeLine) => readonly Mark[];
	readonly hintsOf: (line: CodeLine) => readonly Hint[];
	readonly foldText: (count: number) => string;
	readonly onCursor: (row: number, side: Side | undefined, at: number) => void;
	/** What stands on a line at its end, by side. */
	readonly chipsOf: (line: CodeLine, side: Side) => readonly Chip[];
	/** What is open under a row. */
	readonly under?: { readonly row: number; readonly what: ReactNode } | undefined;
	/** A click with shift. */
	readonly onPeek: (row: number, at: number) => void;
	readonly onDrag: (row: number) => void;
	/** The mouse let go of the lines it went over. */
	readonly onSelected: () => void;
	readonly onUnfold: (row: number) => void;
	readonly onShown: (first: number, last: number) => void;
	readonly ref: Ref<CodeHandle>;
	readonly label: string;
};

export type CodeHandle = {
	/** The rows wholly on screen. */
	readonly shown: () => readonly [first: number, last: number];
	readonly center: (row: number) => void;
	/** Where a row ends, from the top of what shows, and how high a row and all of it are. */
	readonly below: (row: number) => {
		readonly end: number;
		readonly row: number;
		readonly height: number;
		/** Where the cursor stands on it. */
		readonly left: number;
	};
};

export function Code(props: CodeProps) {
	const { lines, rows, split, cursor, focused, selected, jumped, marksOf, hintsOf, chipsOf, foldText, label, under } =
		props;
	const box = useRef<HTMLElement>(null);
	const probe = useRef<HTMLSpanElement>(null);
	const [height, setHeight] = useState(0);
	const [rowHeight, setRowHeight] = useState(18);
	const [top, setTop] = useState(0);
	const [open, setOpen] = useState(0);
	const below = useRef<HTMLDivElement>(null);
	const gap = under === undefined ? 0 : open;
	const startOf = (row: number) => row * rowHeight + (under !== undefined && row > under.row ? gap : 0);
	/** The row at a height, as a fraction: what is open under a row counts as its end. */
	const rowAt = (y: number) => {
		const end = under === undefined ? Number.POSITIVE_INFINITY : (under.row + 1) * rowHeight;
		return (y <= end ? y : Math.max(end, y - gap)) / rowHeight;
	};

	useLayoutEffect(() => {
		const measure = () => {
			setHeight(box.current?.clientHeight ?? 0);
			const row = probe.current?.getBoundingClientRect().height ?? 0;
			if (row > 0) setRowHeight(row);
		};
		measure();
		const watched = new ResizeObserver(measure);
		if (box.current !== null) watched.observe(box.current);
		if (probe.current !== null) watched.observe(probe.current);
		return () => watched.disconnect();
	}, []);

	const isOpen = under !== undefined;
	useLayoutEffect(() => {
		if (!isOpen || below.current === null) return;
		const measure = () => setOpen(below.current?.offsetHeight ?? 0);
		measure();
		const watched = new ResizeObserver(measure);
		watched.observe(below.current);
		return () => watched.disconnect();
	}, [isOpen]);
	const bring = useEffectEvent(() => {
		if (under === undefined || box.current === null) return;
		const [start, end] = [startOf(under.row), (under.row + 1) * rowHeight + gap];
		const over = end - (box.current.scrollTop + height);
		if (over > 0) box.current.scrollTop += Math.min(over, start - box.current.scrollTop);
	});
	const underRow = under?.row;
	useLayoutEffect(() => {
		if (underRow !== undefined && open > 0) bring();
	}, [underRow, open]);

	const shown = (): readonly [number, number] => {
		const from = box.current?.scrollTop ?? 0;
		const tall = box.current?.clientHeight || UNMEASURED * rowHeight;
		return [
			Math.min(Math.ceil(rowAt(from)), rows.length - 1),
			Math.min(Math.floor(rowAt(from + tall)), rows.length) - 1,
		];
	};
	const scrollTo = (row: number) => {
		if (box.current !== null) box.current.scrollTop = Math.max(0, startOf(row));
	};
	useImperativeHandle(props.ref, () => ({
		shown,
		center: (row) => scrollTo(row - Math.floor(height / rowHeight / 2)),
		below: (row) => {
			const edge = box.current?.getBoundingClientRect().left ?? 0;
			const mark = box.current?.querySelector(`[data-as~="cursor"]`)?.getBoundingClientRect().left ?? edge;
			const end = startOf(row) + rowHeight - (box.current?.scrollTop ?? 0);
			return { end, row: rowHeight, height, left: mark - edge };
		},
	}));

	const follow = useEffectEvent((far: boolean) => {
		const [first, last] = shown();
		const page = last - first + 1;
		const margin = Math.min(MARGIN, Math.floor(page / 4));
		if (far) {
			if (cursor.row < first + margin || cursor.row > first + page / 2) scrollTo(cursor.row - Math.floor(page / 4));
		} else if (cursor.row < first + margin) scrollTo(cursor.row - margin);
		else if (cursor.row > last - margin) scrollTo(cursor.row + margin + 1 - height / rowHeight);
	});
	const measured = height > 0;
	useLayoutEffect(() => {
		void jumped;
		if (measured) follow(true);
	}, [jumped, measured]);
	useLayoutEffect(() => {
		void cursor.row;
		follow(false);
	}, [cursor.row]);
	useLayoutEffect(() => {
		void cursor;
		const mark = box.current?.querySelector(`[data-as~="cursor"]`)?.getBoundingClientRect();
		const clip = box.current
			?.querySelector(`[data-cursor] [data-side="${cursor.side}"] [data-text]`)
			?.getBoundingClientRect();
		if (box.current === null || mark === undefined || clip === undefined) return;
		if (mark.right > clip.right) box.current.scrollLeft += mark.right - clip.right + mark.width * MARGIN;
		else if (mark.left < clip.left) box.current.scrollLeft -= clip.left - mark.left + mark.width * MARGIN;
	}, [cursor]);

	const told = useEffectEvent(() => {
		const [first, last] = shown();
		props.onShown(first, last);
	});
	useEffect(() => {
		void [top, height, rows];
		told();
	}, [top, height, rows]);

	const scrolled = () => {
		setTop(box.current!.scrollTop);
		box.current!.style.setProperty("--left", `${box.current!.scrollLeft}px`);
	};

	const place = (event: MouseEvent): { row: number; side: Side | undefined; at: number } | undefined => {
		const element = event.target instanceof Element ? event.target : null;
		const row = element?.closest<HTMLElement>("[data-row]");
		if (row === null || row === undefined) return undefined;
		const side = element!.closest<HTMLElement>("[data-side]")?.dataset.side as Side | undefined;
		return { row: Number(row.dataset.row), side: split ? side : undefined, at: offsetAt(event) };
	};
	const dragging = useRef<number | undefined>(undefined);
	const dragged = useRef(false);
	const press = (event: MouseEvent) => {
		if (event.button !== 0 || (event.target as Element).closest("button, [data-keep]") !== null) return;
		const at = place(event);
		if (at === undefined) return;
		if (event.shiftKey) return props.onPeek(at.row, at.at);
		dragging.current = at.row;
		props.onCursor(at.row, at.side, at.at);
	};
	const drag = (event: MouseEvent) => {
		if (dragging.current === undefined) return;
		if (event.buttons === 0) {
			dragging.current = undefined;
			return;
		}
		const at = place(event);
		if (at === undefined || at.row === dragging.current) return;
		dragging.current = at.row;
		dragged.current = true;
		props.onDrag(at.row);
	};
	const release = () => {
		dragging.current = undefined;
		if (dragged.current) props.onSelected();
		dragged.current = false;
	};

	const first = Math.max(0, Math.floor(rowAt(top)) - SPARE);
	const last = Math.min(rows.length, first + Math.ceil((height || UNMEASURED * rowHeight) / rowHeight) + 2 * SPARE);
	const widest = Math.max(0, ...lines.map(({ t }) => t.length + 3 * (/^\t*/.exec(t)?.[0].length ?? 0)));
	return (
		<section
			aria-label={label}
			className={css.code}
			data-split={split ? "" : undefined}
			onMouseDown={press}
			onMouseMove={drag}
			onMouseUp={release}
			onScroll={scrolled}
			ref={box}
		>
			<span aria-hidden className={css.probe} ref={probe}>
				x
			</span>
			<div
				className={css.room}
				style={{ blockSize: rows.length * rowHeight + gap, "--widest": widest } as CSSProperties}
			>
				<div className={css.rows}>
					{rows.slice(first, last).map((row, i) => {
						const at = first + i;
						const here = at === cursor.row;
						return (
							<div
								className={css.row}
								data-cursor={here ? "" : undefined}
								data-dim={row.dim ? "" : undefined}
								data-row={at}
								data-selected={
									selected !== undefined && at >= selected[0] && at <= selected[1] ? "" : undefined
								}
								key={at}
								style={{ insetBlockStart: startOf(at) }}
							>
								{row.kind === "fold" ? (
									<button className={css.fold} onClick={() => props.onUnfold(at)} type="button">
										⋯ {foldText(row.to - row.from)}
									</button>
								) : row.kind === "line" ? (
									<Line
										chips={[
											...chipsOf(lines[row.line]!, "head"),
											...(lines[row.line]!.k === "del" ? chipsOf(lines[row.line]!, "base") : []),
										]}
										cursor={here && focused ? cursor.at : undefined}
										hints={hintsOf(lines[row.line]!)}
										line={lines[row.line]!}
										marks={marksOf(lines[row.line]!)}
										side="head"
									/>
								) : (
									<>
										<Line
											chips={row.left === undefined ? undefined : chipsOf(lines[row.left]!, "base")}
											cursor={here && focused && cursor.side === "base" ? cursor.at : undefined}
											line={row.left === undefined ? undefined : lines[row.left]}
											side="base"
										/>
										<Line
											chips={row.right === undefined ? undefined : chipsOf(lines[row.right]!, "head")}
											cursor={here && focused && cursor.side === "head" ? cursor.at : undefined}
											hints={row.right === undefined ? undefined : hintsOf(lines[row.right]!)}
											line={row.right === undefined ? undefined : lines[row.right]}
											marks={row.right === undefined ? undefined : marksOf(lines[row.right]!)}
											side="head"
										/>
									</>
								)}
							</div>
						);
					})}
					{under === undefined ? null : (
						<div
							className={css.under}
							data-keep=""
							ref={below}
							style={{ insetBlockStart: (under.row + 1) * rowHeight }}
						>
							{under.what}
						</div>
					)}
				</div>
			</div>
		</section>
	);
}

export const Chips = ({ of }: { readonly of: readonly Chip[] }) =>
	of.map(({ key, text, tone, go }) => (
		<button className={css.chip} data-tone={tone} key={key} onClick={go} tabIndex={-1} type="button">
			{text}
		</button>
	));

type LineProps = {
	readonly line: CodeLine | undefined;
	readonly side: Side;
	readonly cursor: number | undefined;
	readonly marks?: readonly Mark[] | undefined;
	readonly hints?: readonly Hint[] | undefined;
	readonly chips?: readonly Chip[] | undefined;
};

const SIGN = { same: "", add: "+", del: "-" } as const;

const Line = memo(function Line({ line, side, cursor, marks = [], hints = [], chips = [] }: LineProps) {
	if (line === undefined) return <div className={css.line} data-none="" data-side={side} />;
	const { k, n, o, t, s = [] } = line;
	const all = [...marks, ...s.map(([from, to]) => ({ from, to, as: "changed" }))];
	const at = cursor === undefined ? undefined : Math.max(0, Math.min(cursor, t.length - 1));
	// On an empty line the cursor stands on a space.
	const text = at === undefined || t !== "" ? t : " ";
	return (
		<div className={css.line} data-kind={k} data-side={side} data-words={s.length > 0 ? "" : undefined}>
			<span className={css.number}>{side === "base" ? o : n}</span>
			<span className={css.sign}>{SIGN[k]}</span>
			<div className={css.text} data-text="">
				<span>
					{piecesOf(text, at === undefined ? all : [...all, { from: at, to: at + 1, as: "cursor" }]).map(
						({ from, text, as }) => (
							<span data-as={as === "" ? undefined : as} data-from={from} key={from}>
								{text}
							</span>
						),
					)}
				</span>
			</div>
			{hints.map(({ keys, name, go }) => (
				<button className={css.hint} key={keys} onClick={(event) => go(event.shiftKey)} tabIndex={-1} type="button">
					<kbd>{keys}</kbd> {name}
				</button>
			))}
			<Chips of={chips} />
		</div>
	);
});

/** The character of its line the mouse is on. */
function offsetAt({ clientX, clientY, target }: MouseEvent): number {
	const line = (target as Element).closest("[data-side]");
	const text = line?.querySelector("[data-text]");
	if (text === null || text === undefined || clientX < text.getBoundingClientRect().left) return 0;
	const spot = document.caretPositionFromPoint?.(clientX, clientY);
	const node = spot?.offsetNode;
	const piece = (node instanceof Element ? node : node?.parentElement)?.closest<HTMLElement>("[data-from]");
	if (!text.contains(target as Element) || piece === null || piece === undefined) return text.textContent.length;
	return Number(piece.dataset.from) + (spot?.offset ?? 0);
}
