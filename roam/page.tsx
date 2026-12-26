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
import type { Box, Foot, Head, Keys, Note, Parts, Picture, Popup, Row, Span, TreeStep } from "./screen-messages.ts";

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

/** Translates a key hint label (such as `⏎`, `esc`, `space`, `ctrl+d/u`) into terminal input when clicked. */
function hintInput(label: string): string | undefined {
	const first = label.trim().split(/\s+/)[0] ?? "";
	switch (first) {
		case "⏎":
		case "enter":
			return "\r";
		case "esc":
			return "\x1b";
		case "space":
			return " ";
		case "tab":
			return "\t";
		case "ctrl+d/u":
		case "ctrl+d":
			return "\x04";
		case "ctrl+u":
			return "\x15";
		case "ctrl+s":
			return "\x13";
		case "ctrl+p":
			return "\x10";
		default:
			return first === "" ? undefined : first;
	}
}

/** Converts a theme palette map from `Head.palette` into `--trail-*` CSS custom properties. */
function themeVars(palette: Readonly<Record<string, string>> | undefined): CSSProperties | undefined {
	if (palette === undefined) return undefined;
	const style: Record<string, string> = {};
	for (const [token, hex] of Object.entries(palette)) {
		if (hex !== "") style[`--trail-${token}`] = hex;
	}
	return style as CSSProperties;
}

/** A screen of Trail. `data-box`, `data-row` and `data-tab` say what is under the mouse. */
export function Page({ parts, type, dragging, labels }: PageProps) {
	const { head, columns, popup, notes, foot } = parts;
	const drawn = useDrawn(parts);
	const placed = popup !== null && popup.under >= 0;
	let box = 0;
	const last = columns.reduce((sum, { boxes }) => sum + boxes, 0) - 1;
	const pressHint = (key: string) => {
		const seq = hintInput(key);
		if (seq !== undefined) type(seq);
	};
	return (
		<Pictures value={drawn}>
			<div className={css.themed} data-theme={head.theme} style={themeVars(head.palette)}>
				<HeadBar head={head} label={labels.send} onSend={() => type("S")} onToggleRailPosition={() => type("|")} />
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
									<BoxView at={at} box={shown} key={at} onKey={pressHint} under={under}>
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
						<PopupView onKey={pressHint} popup={popup} />
					</div>
				) : null}
				<FootBar foot={foot} onKey={pressHint} />
			</div>
		</Pictures>
	);
}

const HeadBar = memo(function HeadBar({
	head,
	label,
	onSend,
	onToggleRailPosition,
}: {
	readonly head: Head;
	readonly label: string;
	readonly onSend: () => void;
	readonly onToggleRailPosition: () => void;
}) {
	const { title, meta, checks, busy, railPosition } = head;
	return (
		<header className={css.head}>
			<strong>{title}</strong>
			{checks === undefined || checks === "" ? null : (
				<span className={css.checks} data-checks={checks}>
					checks
				</span>
			)}
			{meta.filter(Boolean).map((text) => (
				<span className={css.metaPill} key={text}>
					{text}
				</span>
			))}
			{busy === undefined ? null : <span className={css.busy}>{busy}</span>}
			{railPosition === undefined ? null : (
				<button
					className={css.railToggle}
					onClick={onToggleRailPosition}
					title="Switch call tree between Left Sidebar and Top Bar (|)"
					type="button"
				>
					<span>{railPosition === "top" ? "⊤ Tree: Top" : "◧ Tree: Sidebar"}</span> <kbd>|</kbd>
				</button>
			)}
			<nav className={css.tabs}>
				{head.tabs.map((name, i) => (
					<span aria-current={i === head.tab ? "page" : undefined} data-tab={i} key={name}>
						{name}
					</span>
				))}
			</nav>
			{head.send === true ? (
				<button className={css.sendBtn} onClick={onSend} type="button">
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
	readonly onKey: (key: string) => void;
	/** What stands under the last selected row. */
	readonly children: ReactNode;
};

function BoxView({ at, box, under, onKey, children }: BoxViewProps) {
	const rows = box.rows.map((row, i) => (
		// biome-ignore lint/suspicious/noArrayIndexKey: a row is its place in the box.
		<RowView at={i} key={i} onKey={onKey} row={row} />
	));
	if (under !== undefined) rows.splice(under.under + 1, 0, <PopupView key="popup" onKey={onKey} popup={under} />);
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
		<div className={css.title} data-focused={box.focused} data-tone={box.tone}>
			<span>{box.title}</span>
			<span>{box.tag}</span>
		</div>
	);
}

function PopupView({ popup, onKey }: { readonly popup: Popup; readonly onKey: (key: string) => void }) {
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
					<RowView at={i} key={i} onKey={onKey} row={row} />
				))}
			</div>
			<KeyList keys={popup.keys ?? []} onKey={onKey} />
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

function RowView({
	at,
	row,
	onKey,
}: {
	readonly at: number;
	readonly row: Row;
	readonly onKey?: (key: string) => void;
}) {
	const { k: kind, b: back, s: spans = [], o: other, ob: otherBack, tree } = row;
	if (tree !== undefined) {
		return <TreeRowView at={at} back={back} tree={tree} />;
	}
	if (kind?.startsWith("inline")) {
		return <InlineRowView at={at} back={back} kind={kind} onKey={onKey} spans={spans} />;
	}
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

/** An inline comment, thread or AI finding row, turning trailing action hints into clickable buttons. */
function InlineRowView({
	at,
	back,
	kind,
	spans,
	onKey,
}: {
	readonly at: number;
	readonly back: string | undefined;
	readonly kind: string;
	readonly spans: readonly Span[];
	readonly onKey: ((key: string) => void) | undefined;
}) {
	const actions: { readonly key: string; readonly label: string }[] = [];
	let cut = spans.length;
	while (cut >= 2) {
		const [descText, descStyle] = spans[cut - 1]!;
		const [keyText, keyStyle] = spans[cut - 2]!;
		const trimmedKey = keyText.trim();
		const trimmedDesc = descText.trim();
		if (
			descStyle === "muted" &&
			(keyStyle === "muted" || keyStyle.includes("accent")) &&
			/^[a-z[\]+/⏎]+$/i.test(trimmedKey) &&
			trimmedDesc !== "" &&
			trimmedDesc.length <= 24
		) {
			actions.unshift({ key: trimmedKey, label: trimmedDesc });
			cut -= 2;
		} else {
			break;
		}
	}
	const bodySpans = actions.length > 0 ? spans.slice(0, cut) : spans;
	return (
		<div className={css.row} data-back={back} data-kind={kind} data-row={at}>
			<span className={css.inlineContent}>
				<Spans spans={bodySpans} />
			</span>
			{actions.length > 0 && onKey !== undefined ? (
				<span className={css.inlineActions}>
					{actions.map(({ key, label }) => (
						<button
							className={css.inlineActBtn}
							key={`${key}-${label}`}
							onClick={(event) => {
								event.stopPropagation();
								onKey(key);
							}}
							type="button"
						>
							<kbd>{key}</kbd> {label}
						</button>
					))}
				</span>
			) : null}
		</div>
	);
}

function TreeRowView({
	at,
	back,
	tree,
}: {
	readonly at: number;
	readonly back: string | undefined;
	readonly tree: TreeStep;
}) {
	const {
		role,
		spine,
		depth = 0,
		route,
		active,
		cursor,
		seen,
		method,
		recv,
		add = 0,
		del = 0,
		badge,
		since,
		finding,
		async: isAsync,
	} = tree;
	const isChanged = role === "changed" || role === "added" || role === "deleted";
	return (
		<div
			className={css.treeRow}
			data-active={active === true ? "" : undefined}
			data-back={back}
			data-changed={isChanged ? "" : undefined}
			data-cursor={cursor === true ? "" : undefined}
			data-route={route === true ? "" : undefined}
			data-row={at}
		>
			{Array.from({ length: depth }, (_, i) => (
				// biome-ignore lint/suspicious/noArrayIndexKey: indent guides are indexed by depth.
				<span className={css.treeIndent} key={i} />
			))}
			{spine === undefined ? null : (
				<span className={css.treeSpine} data-route={route === true ? "" : undefined} data-spine={spine} />
			)}
			<span className={css.treeIcon}>
				<TreeIcon active={active} async={isAsync} role={role} seen={seen} />
			</span>
			<span className={css.treeLabel}>
				{recv !== undefined && isChanged ? <span className={css.treeRecv}>{recv}.</span> : null}
				<span className={css.treeMethod}>{method}</span>
				{recv !== undefined && !isChanged ? <span className={css.treeRecvBadge}>{recv}</span> : null}
			</span>
			{isAsync === true ? <span className={css.treeKindPill}>go</span> : null}
			{finding === true ? (
				<span className={css.treeFindingBadge} title="AI finding on this step">
					◆
				</span>
			) : null}
			{since === true ? (
				<span className={css.treeSinceDot} title="Changed since last review">
					●
				</span>
			) : null}
			{add > 0 || del > 0 ? (
				<span className={css.treeDiffPill}>
					{add > 0 ? <span className={css.treeAdd}>+{add}</span> : null}
					{del > 0 ? <span className={css.treeDel}>-{del}</span> : null}
				</span>
			) : badge !== undefined && badge !== "" ? (
				<span className={css.treeBadgePill}>{badge}</span>
			) : null}
		</div>
	);
}

function TreeIcon({
	role,
	active,
	seen,
	async: isAsync,
}: {
	readonly role: TreeStep["role"];
	readonly active: boolean | undefined;
	readonly seen: boolean | undefined;
	readonly async: boolean | undefined;
}) {
	if (role === "entry") {
		return (
			<svg aria-hidden="true" fill="var(--trail-info)" height="11" viewBox="0 0 16 16" width="11">
				<path d="M4 2.5v11l9-5.5-9-5.5z" />
			</svg>
		);
	}
	if (role === "group") {
		return (
			<svg
				aria-hidden="true"
				fill="none"
				height="12"
				stroke="var(--trail-ai-accent)"
				strokeWidth="1.8"
				viewBox="0 0 16 16"
				width="12"
			>
				<path d="M2 8h8M7 4l4 4-4 4" />
				<circle cx="13" cy="8" fill="var(--trail-ai-accent)" r="1.5" stroke="none" />
			</svg>
		);
	}
	if (role === "changed" || role === "added" || role === "deleted") {
		const color = role === "deleted" ? "var(--trail-danger)" : "var(--trail-ok)";
		if (active === true || seen === true) {
			return (
				<svg aria-hidden="true" height="10" viewBox="0 0 10 10" width="10">
					<circle cx="5" cy="5" fill={color} r="4" />
				</svg>
			);
		}
		return (
			<svg aria-hidden="true" height="10" viewBox="0 0 10 10" width="10">
				<circle cx="5" cy="5" fill="none" r="3.5" stroke={color} strokeWidth="1.8" />
			</svg>
		);
	}
	if (isAsync === true) {
		return (
			<svg aria-hidden="true" fill="var(--trail-warn)" height="11" viewBox="0 0 16 16" width="11">
				<path d="M9.5 1.5L3 9h4.5l-1 5.5L13 7H8.5l1-5.5z" />
			</svg>
		);
	}
	return (
		<svg aria-hidden="true" height="8" viewBox="0 0 8 8" width="8">
			<circle cx="4" cy="4" fill="var(--trail-muted)" r="2" />
		</svg>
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

const KeyList = ({ keys, onKey }: { readonly keys: Keys; readonly onKey: (key: string) => void }) =>
	keys.length === 0 ? null : (
		<div className={css.keys}>
			{keys.map(([key, does]) => (
				<button className={css.keyBtn} key={`${key} ${does}`} onClick={() => onKey(key)} type="button">
					<kbd>{key}</kbd> {does}
				</button>
			))}
		</div>
	);

const FootBar = memo(function FootBar({ foot, onKey }: { readonly foot: Foot; readonly onKey: (key: string) => void }) {
	return (
		<footer className={css.foot}>
			{foot.name === "" ? null : <b className={css.footFocus}>{foot.name}</b>}
			<KeyList keys={foot.keys} onKey={onKey} />
			{foot.pending === undefined ? null : <kbd>{foot.pending}</kbd>}
			<KeyList keys={foot.global} onKey={onKey} />
		</footer>
	);
});
