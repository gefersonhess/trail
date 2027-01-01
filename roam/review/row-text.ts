import { useMessages } from "@earendil-works/pi-roam/v1/web";
import type { Outline } from "../trail/review-messages.ts";
import { messages } from "./messages.ts";
import { fileName, nameOf, nodeOf, sizeOf, stopAt, stopSeen } from "./model.ts";
import { pathName, type TreeItem } from "./tree-rows.ts";

/** What the call tree says of one of its items, wherever it is drawn. */
export type RowText = {
	readonly number: string;
	readonly mark: "◇" | "●" | "○" | "";
	readonly name: string;
	readonly tag: string;
	readonly title: string;
	readonly status: "added" | "deleted" | "changed" | "context";
	/** What the tag is about: the place they left, or the one in the window. */
	readonly about?: "was" | "peek";
};

export type Marked = {
	readonly outline: Outline;
	readonly seen: ReadonlySet<string>;
	/** The function they came from, when they just jumped to another branch. */
	readonly was: string | undefined;
	/** The function or file in the floating window. */
	readonly peek: string | undefined;
};

export function useRowText({ outline, seen, was, peek }: Marked): (item: TreeItem) => RowText {
	const { t } = useMessages(messages);
	const plain = { number: "", mark: "", tag: "", title: "", status: "changed" } as const;
	const number = (stop: { readonly node?: string; readonly file: string }) => {
		const at = stopAt(outline, stop);
		return at < 0 ? "" : `${at + 1}`;
	};
	const size = (stop: { readonly node?: string; readonly file: string }) => {
		const { added, removed } = sizeOf(outline, stop);
		return [added > 0 && `+${added}`, removed > 0 && `-${removed}`].filter(Boolean).join(" ");
	};
	return (item) => {
		switch (item.kind) {
			case "path": {
				const stops = outline.stops.filter((stop) => stop.path === item.path);
				const done = stops.filter((stop) => stopSeen(outline, stop, seen)).length;
				return { ...plain, name: pathName(outline, outline.paths[item.path]!), tag: `${done}/${stops.length}` };
			}
			case "types":
				return { ...plain, name: t("types") };
			case "files":
				return { ...plain, name: t("files") };
			case "more":
				return { ...plain, name: t("more", item.count) };
			case "file": {
				const stop = { file: item.file };
				return {
					...plain,
					number: number(stop),
					mark: stopSeen(outline, stop, seen) ? "●" : "○",
					name: fileName(item.file),
					title: item.file,
					...(peek === item.file
						? { tag: t("inWindow"), about: "peek" }
						: { tag: item.unbuilt ? t("unbuilt") : size(stop) }),
				};
			}
			case "row": {
				const { row } = item;
				const node = nodeOf(outline, row.node);
				if (node === undefined) return { ...plain, name: "" };
				const stop = { node: row.node, file: node.file };
				const changed = node.status !== "context" && row.kind === "node";
				const name =
					row.kind === "group"
						? t("callers", row.count ?? 0, node.short)
						: (row.chain ?? [row.node]).map((id) => nameOf(outline, id)).join(" › ");
				const join = row.join === true;
				const about =
					join || row.kind === "group"
						? undefined
						: peek === row.node
							? "peek"
							: was === row.node
								? "was"
								: undefined;
				const tag =
					about !== undefined
						? t(about === "peek" ? "inWindow" : "wereHere")
						: join
							? t("above")
							: !changed
								? ""
								: node.status === "added"
									? t("new")
									: node.status === "deleted"
										? t("gone")
										: size(stop);
				return {
					number: changed && !join ? number(stop) : "",
					mark: !changed ? "◇" : stopSeen(outline, stop, seen) ? "●" : "○",
					name,
					tag,
					title: `${name}  ${node.file}${node.condition === undefined ? "" : `  ${node.condition}`}`,
					status: changed ? node.status : "context",
					...(about === undefined ? {} : { about }),
				};
			}
		}
	};
}
