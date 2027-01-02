import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { useEffect, useRef } from "react";
import { bandOf } from "./band.ts";
import { messages } from "./messages.ts";
import { type Spot, stopSeen } from "./model.ts";
import css from "./review.module.css";
import { type Marked, type RowText, useRowText } from "./row-text.ts";
import { itemAt, type TreeItem } from "./tree-rows.ts";

export type TreeProps = Marked & {
	readonly items: readonly TreeItem[];
	readonly folded: ReadonlySet<number>;
	readonly here: Spot | undefined;
	/** The item the keys are on, while they are for the tree. */
	readonly cursor: number | undefined;
	readonly onPick: (item: TreeItem, inWindow: boolean) => void;
	readonly onOverview: () => void;
};

/** What a button of the tree is made of, in the tree and in the band alike. */
function buttonOf({ here, cursor, onPick }: TreeProps, item: TreeItem, i: number, current: number, text: RowText) {
	return {
		"aria-current": current === i ? "true" : undefined,
		className: css.item,
		"data-about": text.about,
		"data-cursor": cursor === i ? "" : undefined,
		"data-item": i,
		"data-kind": item.kind,
		"data-on-way":
			item.kind === "row" && here?.path === item.path && here.route.includes(item.row.node) ? "" : undefined,
		"data-status": text.status,
		onClick: (event: { readonly shiftKey: boolean }) => onPick(item, event.shiftKey),
		tabIndex: -1,
		title: text.title,
		type: "button",
	} as const;
}

/** Keeps the item they are on in sight. */
function useInSight(item: number) {
	const box = useRef<HTMLElement>(null);
	useEffect(() => {
		box.current?.querySelector(`[data-item="${item}"]`)?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
	}, [item]);
	return box;
}

const markOf = (text: RowText, current: boolean) => (current ? "▶" : text.mark);

/** The change as its calls: who reaches it, in the order of the numbers. */
export function Tree(props: TreeProps) {
	const { outline, items, folded, seen, here, cursor, onOverview } = props;
	const { t } = useMessages(messages);
	const textOf = useRowText(props);
	const current = itemAt(outline, items, here);
	const box = useInSight(cursor ?? current);
	return (
		<>
			<button
				aria-current={here === undefined ? "true" : undefined}
				className={css.item}
				onClick={onOverview}
				tabIndex={-1}
				type="button"
			>
				<span className={css.name}>{t("overview")}</span>
			</button>
			<nav aria-label={t("callTree")} className={css.tree} ref={box}>
				<h3 className={css.heading}>
					<span>{t("paths")}</span>
					<span className={css.tag}>
						{t(
							"seen",
							outline.stops.filter((stop) => stopSeen(outline, stop, seen)).length,
							outline.stops.length,
						)}
					</span>
				</h3>
				{items.map((item, i) => {
					const text = textOf(item);
					if (item.kind === "types" || item.kind === "files") {
						return (
							<h3 className={css.heading} key={`${item.kind} ${item.kind === "types" ? item.path : ""}`}>
								{text.name}
							</h3>
						);
					}
					const button = buttonOf(props, item, i, current, text);
					if (item.kind === "path" || item.kind === "more") {
						return (
							<button {...button} key={`${item.kind} ${item.path}`}>
								{item.kind === "more" ? null : (
									<span className={css.glyph}>{folded.has(item.path) ? "▸" : "▾"} </span>
								)}
								<span className={css.name}>{text.name}</span>
								<span className={css.tag}>{text.tag}</span>
							</button>
						);
					}
					if (text.name === "") return null;
					return (
						<button {...button} key={item.kind === "file" ? item.file : `${item.path} ${item.index}`}>
							<span className={css.at}>{text.number}</span>
							{item.kind === "file" ? null : <span className={css.glyph}>{item.lines}</span>}
							<span className={css.mark} data-seen={text.mark === "●" ? "" : undefined}>
								{markOf(text, current === i)}{" "}
							</span>
							<span className={css.name}>{text.name}</span>
							<span className={css.tag}>{text.tag}</span>
						</button>
					);
				})}
				{outline.hidden.length === 0 ? null : (
					<p className={css.quiet} title={outline.hidden.join("\n")}>
						{t("hidden", outline.hidden.length)}
					</p>
				)}
			</nav>
		</>
	);
}

type Part = "paths" | "types" | "files";
const partOf = (item: TreeItem | undefined): Part =>
	item?.kind === "file" ? "files" : item?.kind === "row" && item.row.type === true ? "types" : "paths";

/** The same tree on its side, in a band above or below the code: one part of it at a time. */
export function Band(props: TreeProps & { readonly part: Part | undefined; readonly onPart: (part: Part) => void }) {
	const { outline, items, seen, here, cursor, part, onPart, onOverview } = props;
	const { t } = useMessages(messages);
	const textOf = useRowText(props);
	const current = itemAt(outline, items, here);
	const box = useInSight(cursor ?? current);
	const shown = cursor !== undefined ? partOf(items[cursor]) : (part ?? partOf(items[current]));
	const count = { types: 0, files: 0, paths: 0 };
	for (const item of items) if (item.kind === "row" || item.kind === "file") count[partOf(item)]++;
	const drawn = items.map((item, i) => {
		const text = textOf(item);
		const before = [text.number, markOf(text, current === i)].filter((piece) => piece !== "").join(" ");
		const [lead, tail] = [before === "" ? "" : `${before} `, text.tag === "" ? "" : ` ${text.tag}`];
		return {
			width: lead.length + text.name.length + tail.length,
			button: (
				// biome-ignore lint/suspicious/noArrayIndexKey: an item is its place.
				<button key={i} {...buttonOf(props, item, i, current, text)}>
					<span className={css.mark}>{lead}</span>
					<span>{text.name}</span>
					<span className={css.size}>{tail}</span>
				</button>
			),
		};
	});
	const done = outline.stops.filter((stop) => stopSeen(outline, stop, seen)).length;
	return (
		<nav aria-label={t("callTree")} className={css.band} ref={box}>
			<div className={css.parts}>
				<button
					aria-current={here === undefined ? "true" : undefined}
					onClick={onOverview}
					tabIndex={-1}
					type="button"
				>
					{t("overview")}
				</button>
				{(["paths", "types", "files"] as const).map((one) =>
					count[one] === 0 ? null : (
						<button
							aria-pressed={shown === one}
							key={one}
							onClick={() => onPart(one)}
							tabIndex={-1}
							type="button"
						>
							{t(one)}{" "}
							<span className={css.size}>
								{one === "paths" ? t("progress", done, outline.stops.length) : count[one]}
							</span>
						</button>
					),
				)}
			</div>
			{shown === "paths" ? (
				<div className={css.lanes}>
					{bandOf(items, (i) => drawn[i]!.width).map((line, i) => {
						let column = 0;
						return (
							// biome-ignore lint/suspicious/noArrayIndexKey: a line is its place.
							<div className={css.lane} key={i}>
								{line.map((piece) => {
									const gap = " ".repeat(Math.max(0, piece.column - column));
									const { width, button } =
										"rule" in piece ? { width: piece.rule.length, button: null } : drawn[piece.item]!;
									column = piece.column + width;
									return (
										button ?? (
											<span className={css.glyph} key={piece.column}>
												{gap}
												{"rule" in piece ? piece.rule : ""}
											</span>
										)
									);
								})}
							</div>
						);
					})}
				</div>
			) : (
				<div className={css.lanes} data-wrap="">
					{items.map((item, i) =>
						item.kind !== "types" && item.kind !== "files" && partOf(item) === shown ? drawn[i]!.button : null,
					)}
				</div>
			)}
		</nav>
	);
}
