import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { useEffect, useRef } from "react";
import type { Outline } from "../trail/review-messages.ts";
import { messages } from "./messages.ts";
import { fileName, nameOf, nodeOf, type Spot, sizeOf, stopAt, stopSeen } from "./model.ts";
import css from "./review.module.css";
import { itemAt, pathName, type TreeItem } from "./tree-rows.ts";

export type TreeProps = {
	readonly outline: Outline;
	readonly items: readonly TreeItem[];
	readonly folded: ReadonlySet<number>;
	readonly seen: ReadonlySet<string>;
	readonly here: Spot | undefined;
	/** The function they came from, when they just jumped to another branch. */
	readonly was: string | undefined;
	/** The item the keys are on, while they are for the tree. */
	readonly cursor: number | undefined;
	readonly onPick: (item: TreeItem) => void;
};

/** The change as its calls: who reaches it, in the order of the numbers. */
export function Tree({ outline, items, folded, seen, here, was, cursor, onPick }: TreeProps) {
	const { t } = useMessages(messages);
	const box = useRef<HTMLElement>(null);
	const current = itemAt(outline, items, here);
	const shown = cursor ?? current;
	useEffect(() => {
		box.current?.querySelector(`[data-item="${shown}"]`)?.scrollIntoView?.({ block: "nearest" });
	}, [shown]);
	const number = (stop: { readonly node?: string; readonly file: string }) => {
		const at = stopAt(outline, stop);
		return at < 0 ? "" : at + 1;
	};
	const size = (stop: { readonly node?: string; readonly file: string }) => {
		const { added, removed } = sizeOf(outline, stop);
		return [added > 0 && `+${added}`, removed > 0 && `-${removed}`].filter(Boolean).join(" ");
	};
	const count = outline.stops.length;
	return (
		<nav aria-label={t("callTree")} className={css.tree} ref={box}>
			<Heading
				text={t("paths")}
				tag={t("seen", outline.stops.filter((stop) => stopSeen(outline, stop, seen)).length, count)}
			/>
			{items.map((item, i) => {
				const line = {
					"data-item": i,
					"data-cursor": cursor === i ? "" : undefined,
					onClick: () => onPick(item),
					tabIndex: -1,
					type: "button",
				} as const;
				switch (item.kind) {
					case "path": {
						const path = outline.paths[item.path]!;
						const stops = outline.stops.filter((stop) => stop.path === item.path);
						const done = stops.filter((stop) => stopSeen(outline, stop, seen)).length;
						return (
							<button {...line} className={css.item} data-kind="path" key={`path ${path.id}`}>
								<span className={css.glyph}>{folded.has(item.path) ? "▸" : "▾"} </span>
								<span className={css.name}>{pathName(outline, path)}</span>
								<span className={css.tag}>
									{done}/{stops.length}
								</span>
							</button>
						);
					}
					case "types":
						return <Heading key={`types ${item.path}`} small text={t("types")} />;
					case "files":
						return <Heading key="files" text={t("files")} />;
					case "more":
						return (
							<button {...line} className={css.item} data-kind="more" key={`more ${item.path}`}>
								<span className={css.name}>{t("more", item.count)}</span>
							</button>
						);
					case "file": {
						const stop = { file: item.file };
						return (
							<button
								{...line}
								aria-current={current === i ? "true" : undefined}
								className={css.item}
								key={`file ${item.file}`}
								title={item.file}
							>
								<span className={css.at}>{number(stop)}</span>
								<span className={css.mark}>
									{current === i ? "▶" : stopSeen(outline, stop, seen) ? "●" : "○"}{" "}
								</span>
								<span className={css.name}>{fileName(item.file)}</span>
								<span className={css.tag}>{item.unbuilt ? t("unbuilt") : size(stop)}</span>
							</button>
						);
					}
					case "row": {
						const { row, lines, path, index } = item;
						const node = nodeOf(outline, row.node);
						if (node === undefined) return null;
						const stop = { node: row.node, file: node.file };
						const changed = node.status !== "context" && row.kind === "node";
						const name =
							row.kind === "group"
								? t("callers", row.count ?? 0, node.short)
								: (row.chain ?? [row.node]).map((id) => nameOf(outline, id)).join(" › ");
						const fresh = was === row.node && row.join !== true;
						const tag = fresh
							? t("wereHere")
							: row.join === true
								? t("above")
								: !changed
									? ""
									: node.status === "added"
										? t("new")
										: node.status === "deleted"
											? t("gone")
											: size(stop);
						return (
							<button
								{...line}
								aria-current={current === i ? "true" : undefined}
								className={css.item}
								data-on-way={here?.path === path && here.route.includes(row.node) ? "" : undefined}
								data-status={changed ? node.status : "context"}
								data-was={fresh ? "" : undefined}
								key={`row ${path} ${index}`}
								title={`${name}  ${node.file}${node.condition === undefined ? "" : `  ${node.condition}`}`}
							>
								<span className={css.at}>{changed && row.join !== true ? number(stop) : ""}</span>
								<span className={css.glyph}>{lines}</span>
								<span
									className={css.mark}
									data-seen={changed && stopSeen(outline, stop, seen) ? "" : undefined}
								>
									{current === i ? "▶" : !changed ? "◇" : stopSeen(outline, stop, seen) ? "●" : "○"}{" "}
								</span>
								<span className={css.name}>{name}</span>
								<span className={css.tag}>{tag}</span>
							</button>
						);
					}
					default:
						return null;
				}
			})}
			{outline.hidden.length === 0 ? null : (
				<p className={css.quiet} title={outline.hidden.join("\n")}>
					{t("hidden", outline.hidden.length)}
				</p>
			)}
		</nav>
	);
}

const Heading = ({
	text,
	tag = "",
	small = false,
}: {
	readonly text: string;
	readonly tag?: string;
	readonly small?: boolean;
}) => (
	<h3 className={css.heading} data-small={small ? "" : undefined}>
		<span>{text}</span>
		<span className={css.tag}>{tag}</span>
	</h3>
);
