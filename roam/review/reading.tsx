import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { type Ref, useMemo, useState } from "react";
import type { CodeLine, Outline } from "../trail/review-messages.ts";
import { type Chip, Code, type CodeHandle, type CodeProps, type Hint } from "./code.tsx";
import { foundIn } from "./find.ts";
import { messages } from "./messages.ts";
import { type Files, landed, nameOf, nodeOf } from "./model.ts";
import { callsOn, into, type Nav, out, ways } from "./moves.ts";
import type { Mark } from "./pieces.ts";
import css from "./review.module.css";
import { rowOfLine, rowsOf } from "./rows.ts";
import { toRow, type View } from "./travel.ts";

const NO_LINES: readonly CodeLine[] = [];
const NONE: ReadonlySet<number> = new Set();

type Folds = {
	readonly of: unknown;
	/** The folds opened by hand. */
	readonly open: ReadonlySet<number>;
	/** A whole file shows its unchanged lines too. */
	readonly whole: boolean;
};

/** The code at a place in the review, as rows, with what is folded away in it. */
export function useReading(outline: Outline | undefined, files: Files, nav: Nav, split: boolean) {
	const here = nav.here === undefined ? undefined : landed(nav.here, files);
	const file = here === undefined ? undefined : files[here.file];
	const node = outline === undefined ? undefined : nodeOf(outline, here?.node);
	const lines = file?.lines ?? NO_LINES;
	const [around, setAround] = useState(true);
	const of = `${outline?.review} ${here?.file} ${here?.node}`;
	const [kept, setKept] = useState<Folds>({ of, open: NONE, whole: here?.whole === true });
	const { open, whole } = kept.of === of ? kept : { open: NONE, whole: here?.whole === true };
	// A file of its own starts with its unchanged lines folded away, a function with its file around it.
	const folded = node === undefined ? !whole : !around;
	const rows = useMemo(() => rowsOf(lines, { node, split, folded, open }), [lines, node, split, folded, open]);
	const row = here === undefined ? -1 : Math.max(0, rowOfLine(rows, lines, here.side, here.line));
	return {
		now: { ...nav, here } as Nav,
		here,
		file,
		node,
		lines,
		rows,
		row,
		split,
		fold: () => (node === undefined ? setKept({ of, open, whole: !whole }) : setAround(!around)),
		unfold: (at: number) => {
			const fold = rows[at];
			if (fold?.kind !== "fold") return;
			setKept({ of, open: new Set([...open, fold.from]), whole });
		},
	};
}
export type Read = ReturnType<typeof useReading>;

export type ReadingProps = {
	readonly read: Read;
	readonly outline: Outline;
	readonly files: Files;
	readonly seen: ReadonlySet<string>;
	readonly focused: boolean;
	/** The text that is looked for, marked wherever it is. */
	readonly query?: string;
	readonly selected?: readonly [first: number, last: number] | undefined;
	readonly jumped: unknown;
	readonly label: string;
	readonly onNav: (nav: Nav, inWindow: boolean) => void;
	readonly onCursor: (nav: Nav) => void;
	readonly onDrag?: (row: number) => void;
	readonly onSelected?: () => void;
	readonly chipsOf?: CodeProps["chipsOf"];
	readonly under?: CodeProps["under"];
	readonly onShown?: (first: number, last: number) => void;
	readonly ref: Ref<CodeHandle>;
};

const nothing = () => {};
const NO_CHIPS: readonly Chip[] = [];
const noChips = () => NO_CHIPS;

/** A file of the review: its code, or why it can't show. */
export function Reading({ read, outline, files, seen, query = "", onNav, onCursor, ...rest }: ReadingProps) {
	const { t } = useMessages(messages);
	const { here, file, lines, rows, row, split, now } = read;
	if (here === undefined) return null;
	if (file?.error !== undefined) return <p className={css.wait}>{file.error}</p>;
	if (file?.lines === undefined) return <p className={css.wait}>{t("reading")}</p>;
	if (outline.files.find((one) => one.path === here.file)?.binary === true)
		return <p className={css.wait}>{t("binary")}</p>;

	const ground = { outline, files, seen };
	const view: View = { lines, rows, row, split, screen: [row, row] };
	const calls = (one: CodeLine) => (one.n === undefined ? [] : callsOn(files, { ...here, side: "head", line: one.n }));
	const marksOf = (one: CodeLine): readonly Mark[] => [
		...calls(one).flatMap(({ at, end }) => (at < 0 ? [] : [{ from: at, to: end, as: "call" }])),
		...foundIn(one.t, query),
	];
	const named = here.node === undefined ? undefined : file.names?.[here.node];
	const isNamed = (one: CodeLine) =>
		named !== undefined &&
		(named.side === "head" ? one.n : one.o) === named.line &&
		!(named.side === "base" && one.k === "same");
	const enter = (line: number, nth: number) => into({ ...now, here: { ...here, side: "head", line } }, ground, nth);
	const hintsOf = (one: CodeLine): readonly Hint[] => [
		...(isNamed(one) ? ways(outline, here) : []).map((id, i) => ({
			keys: `${i === 0 ? "" : i + 1}[[`,
			name: nameOf(outline, id),
			go: (inWindow: boolean) => onNav(out(now, ground, i + 1), inWindow),
		})),
		...calls(one).map(({ to }, i) => ({
			keys: `${i === 0 ? "" : i + 1}]]`,
			name: nameOf(outline, to),
			go: (inWindow: boolean) => onNav(enter(one.n!, i + 1), inWindow),
		})),
	];
	return (
		<Code
			{...rest}
			chipsOf={rest.chipsOf ?? noChips}
			cursor={{ row, side: here.side, at: here.at }}
			foldText={(hidden) => t("folded", hidden)}
			hintsOf={hintsOf}
			lines={lines}
			marksOf={marksOf}
			onCursor={(to, side, at) => onCursor(toRow(now, view, to, side, at))}
			onDrag={rest.onDrag ?? nothing}
			onSelected={rest.onSelected ?? nothing}
			onPeek={(to, at) => {
				const shown = rows[to];
				const index = shown?.kind === "line" ? shown.line : shown?.kind === "pair" ? shown.right : undefined;
				const one = index === undefined ? undefined : lines[index];
				if (one?.n === undefined) return;
				const nth = calls(one).findIndex((call) => at >= call.at && at < call.end);
				if (nth >= 0) onNav(enter(one.n, nth + 1), true);
			}}
			onShown={rest.onShown ?? nothing}
			onUnfold={read.unfold}
			rows={rows}
			selected={rest.selected}
			split={split}
		/>
	);
}
