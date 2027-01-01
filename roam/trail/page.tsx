import {
	type CSSProperties,
	createContext,
	memo,
	type ReactNode,
	use,
	useEffect,
	useLayoutEffect,
	useRef,
	useState,
} from "react";
import css from "./page.module.css";
import type { Box, Foot, Head, Keys, Note, Parts, Picture, Popup, Row, Span } from "./screen-messages.ts";

/** Room each part takes beside the rows, for `cellsIn`; page.module.css draws them as high. */
const ROW_PX = 18;
const BARS_PX = 52;
/** What the app counts for the edges a terminal draws: the header, the footer, and a line over and under each box. */
const HEADER_AND_FOOTER = 2;

/** The cells a page of this size has room for, as the app counts them. */
export function cellsIn(width: number, height: number, cell: number): readonly [columns: number, rows: number] {
	const rows = Math.floor((height - BARS_PX) / ROW_PX) + HEADER_AND_FOOTER;
	return [Math.min(Math.max(Math.floor(width / cell), 20), 1000), Math.min(Math.max(rows, 8), 1000)];
}

export type PageProps = {
	readonly parts: Parts;
	/** Types keys, as if the person had. */
	readonly type: (keys: string) => void;
	/** The mouse is selecting: a menu under the lines would be in its way. */
	readonly dragging: boolean;
	readonly labels: {
		readonly send: string;
		readonly ask: string;
		readonly comment: string;
		readonly note: string;
		readonly copy: string;
	};
};

/** A screen of Trail. `data-box`, `data-row` and `data-tab` say what is under the mouse. */
export function Page({ parts, type, dragging, labels }: PageProps) {
	const { head, columns, popup, notes, foot } = parts;
	const drawn = useDrawn(parts);
	const placed = popup !== null && popup.under >= 0;
	let box = 0;
	const last = columns.reduce((sum, { boxes }) => sum + boxes, 0) - 1;
	return (
		<Pictures value={drawn}>
			<HeadBar head={head} label={labels.send} onSend={() => type("S")} />
			<div className={css.columns} data-dimmed={popup !== null && !placed ? "" : undefined}>
				{columns.map(({ w, boxes }, i) => (
					<div
						className={css.column}
						// biome-ignore lint/suspicious/noArrayIndexKey: a column is its place on the screen.
						key={i}
						style={i === columns.length - 1 ? undefined : { inlineSize: `calc(${w} * 1ch)`, flex: "none" }}
					>
						{Array.from({ length: boxes }, () => {
							const at = box++;
							const shown = parts[`box${at}`];
							if (shown === undefined) return null;
							const under = at === last && placed ? popup : undefined;
							return (
								<BoxView at={at} box={shown} key={at} under={under}>
									{shown.selected >= 0 && popup === null && !dragging ? (
										<Menu labels={labels} type={type} />
									) : null}
								</BoxView>
							);
						})}
					</div>
				))}
			</div>
			<NoteList notes={notes} />
			{popup !== null && !placed ? (
				<div className={css.over}>
					<PopupView popup={popup} />
				</div>
			) : null}
			<FootBar foot={foot} />
		</Pictures>
	);
}

const HeadBar = memo(function HeadBar({
	head,
	label,
	onSend,
}: {
	readonly head: Head;
	readonly label: string;
	readonly onSend: () => void;
}) {
	const { title, meta, checks, busy } = head;
	return (
		<header className={css.head}>
			<strong>{title}</strong>
			{checks === undefined || checks === "" ? null : (
				<span className={css.checks} data-checks={checks}>
					checks
				</span>
			)}
			{meta.filter(Boolean).map((text) => (
				<span key={text}>{text}</span>
			))}
			{busy === undefined ? null : <span className={css.busy}>{busy}</span>}
			<nav className={css.tabs}>
				{head.tabs.map((name, i) => (
					<span aria-current={i === head.tab ? "page" : undefined} data-tab={i} key={name}>
						{name}
					</span>
				))}
			</nav>
			{head.send === true ? (
				<button onClick={onSend} type="button">
					<kbd>S</kbd> {label}
				</button>
			) : null}
		</header>
	);
});

type BoxViewProps = {
	readonly at: number;
	readonly box: Box;
	/** The popup that belongs under one of its rows. */
	readonly under: Popup | undefined;
	/** What stands under the last selected row. */
	readonly children: ReactNode;
};

function BoxView({ at, box, under, children }: BoxViewProps) {
	const rows = box.rows.map((row, i) => (
		// biome-ignore lint/suspicious/noArrayIndexKey: a row is its place in the box.
		<RowView at={i} key={i} row={row} />
	));
	if (under !== undefined) rows.splice(under.under + 1, 0, <PopupView key="popup" popup={under} />);
	else if (children !== null) {
		rows.splice(box.selected + 1, 0, <div key="menu">{children}</div>);
	}
	return (
		<section
			className={css.box}
			data-box={at}
			data-focused={box.focused}
			data-name={box.name}
			style={{ "--trail-rows": box.h } as CSSProperties}
		>
			<Title box={box} />
			<div className={css.rows}>{rows}</div>
		</section>
	);
}

function Title({ box }: { readonly box: Box }) {
	if (box.title === "" && box.tag === undefined) return null;
	return (
		<div className={css.title} data-tone={box.tone}>
			<span>{box.title}</span>
			<span>{box.tag}</span>
		</div>
	);
}

function PopupView({ popup }: { readonly popup: Popup }) {
	const own = useRef<HTMLDivElement>(null);
	// Under a row near the bottom, the rows above it move up to make room.
	useLayoutEffect(() => {
		own.current?.scrollIntoView?.({ block: "nearest" });
	});
	return (
		<div
			className={css.popup}
			data-box={-1}
			data-tone={popup.tone}
			ref={own}
			role="dialog"
			aria-label={popup.title}
			style={{ inlineSize: `min(100%, ${popup.w}ch)` }}
		>
			<Title box={popup} />
			<div className={css.rows}>
				{popup.rows.map((row, i) => (
					// biome-ignore lint/suspicious/noArrayIndexKey: a row is its place in the box.
					<RowView at={i} key={i} row={row} />
				))}
			</div>
			<KeyList keys={popup.keys ?? []} />
		</div>
	);
}

/** What can be done with the lines the mouse or V selected. */
function Menu({ labels, type }: Pick<PageProps, "labels" | "type">) {
	const items = [
		["i", "i", labels.ask],
		["c", "cc", labels.comment],
		["gn", "gn", labels.note],
		["y", "y", labels.copy],
	] as const;
	return (
		<div className={css.menu} role="menu">
			{items.map(([key, keys, label]) => (
				<button key={key} onClick={() => type(keys)} role="menuitem" type="button">
					<kbd>{key}</kbd> {label}
				</button>
			))}
		</div>
	);
}

function RowView({ at, row }: { readonly at: number; readonly row: Row }) {
	const { k: kind, b: back, s: spans = [], o: other, ob: otherBack } = row;
	if (other === undefined) {
		return (
			<div className={css.row} data-back={back} data-kind={kind} data-row={at}>
				<Spans spans={spans} />
			</div>
		);
	}
	return (
		<div className={css.row} data-halves="" data-kind={kind} data-row={at}>
			<div data-back={back}>
				<Spans spans={spans} />
			</div>
			<div data-back={otherBack} data-half="">
				<Spans spans={other} />
			</div>
		</div>
	);
}

const Spans = ({ spans }: { readonly spans: readonly Span[] }) =>
	spans.map(([text, style, cells, slice], i) => (
		<span
			className={slice === undefined ? undefined : css.slice}
			data-style={style === "" ? undefined : style}
			// biome-ignore lint/suspicious/noArrayIndexKey: a span is its place in the row.
			key={i}
			style={cells === undefined ? undefined : { display: "inline-block", inlineSize: `${cells}ch` }}
		>
			{slice === undefined ? text : <Slice id={slice[0]} row={slice[1]} />}
		</span>
	));

type Drawn = Pick<Picture, "cols" | "rows"> & { readonly url: string };
const Pictures = createContext<ReadonlyMap<string, Drawn>>(new Map());

/** One row of a picture: all of it, moved up behind the row's edges. */
function Slice({ id, row }: { readonly id: number; readonly row: number }) {
	const drawn = use(Pictures).get(`pic${id}`);
	if (drawn === undefined) return null;
	const { url, cols, rows } = drawn;
	return (
		<img
			alt=""
			draggable={false}
			src={url}
			style={{
				inlineSize: `${cols}ch`,
				blockSize: `calc(${rows} * var(--trail-row))`,
				marginBlockStart: `calc(${-row} * var(--trail-row))`,
			}}
		/>
	);
}

/** The pictures the page has, as addresses the browser draws them from. */
function useDrawn(parts: Parts): ReadonlyMap<string, Drawn> {
	const [drawn, setDrawn] = useState<ReadonlyMap<string, Drawn>>(new Map());
	const made = useRef(new Map<string, Drawn & { readonly from: Picture }>());
	useLayoutEffect(() => {
		const all = made.current;
		let changed = false;
		for (const [name, part] of Object.entries(parts)) {
			if (!/^pic\d+$/.test(name)) continue;
			const [from, was] = [part as Picture | null, all.get(name)];
			if (was?.from === from || (was === undefined && from === null)) continue;
			changed = true;
			if (was !== undefined) URL.revokeObjectURL(was.url);
			all.delete(name);
			if (from === null) continue;
			const blob = new Blob([Uint8Array.from(atob(from.png), (byte) => byte.charCodeAt(0))], { type: "image/png" });
			all.set(name, { from, url: URL.createObjectURL(blob), cols: from.cols, rows: from.rows });
		}
		if (changed) setDrawn(new Map(all));
	}, [parts]);
	useEffect(
		() => () => {
			for (const { url } of made.current.values()) URL.revokeObjectURL(url);
			made.current.clear();
		},
		[],
	);
	return drawn;
}

const NoteList = memo(function NoteList({ notes }: { readonly notes: readonly Note[] }) {
	if (notes.length === 0) return null;
	return (
		<div className={css.notes} data-notes="" aria-live="polite">
			{notes.map(({ level, text, why }) => (
				<div data-level={level} key={text}>
					{text}
					{why === undefined ? null : <small>{why}</small>}
				</div>
			))}
		</div>
	);
});

const KeyList = ({ keys }: { readonly keys: Keys }) =>
	keys.length === 0 ? null : (
		<div className={css.keys}>
			{keys.map(([key, does]) => (
				<span key={`${key} ${does}`}>
					<kbd>{key}</kbd> {does}
				</span>
			))}
		</div>
	);

const FootBar = memo(function FootBar({ foot }: { readonly foot: Foot }) {
	return (
		<footer className={css.foot}>
			{foot.name === "" ? null : <b>{foot.name}</b>}
			<KeyList keys={foot.keys} />
			{foot.pending === undefined ? null : <kbd>{foot.pending}</kbd>}
			<KeyList keys={foot.global} />
		</footer>
	);
});
