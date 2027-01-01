import { Markdown } from "@earendil-works/elanor-markdown/react";
import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { type CSSProperties, type ReactNode, type RefObject, useRef, useState } from "react";
import type { Outline, PlaceOfName } from "../trail/review-messages.ts";
import { LIBRARY, type ReviewClient } from "./client.ts";
import type { CodeHandle } from "./code.tsx";
import type { Command } from "./keys.ts";
import { messages } from "./messages.ts";
import { atNode, type Spot } from "./model.ts";
import { goTo, type Nav } from "./moves.ts";
import { nameAt } from "./pieces.ts";
import type { Read } from "./reading.tsx";
import css from "./review.module.css";
import { isInside } from "./rows.ts";
import { indexOf } from "./travel.ts";

/** gopls draws a line between what a name is and what is written about it. */
const RULE = /\n\n---\n\n/g;

type Card = {
	readonly name: string;
	readonly style: CSSProperties;
	/** Where the cursor is. It goes with the card. */
	readonly at: string;
	/** Undefined until the language server answers. */
	readonly text?: string;
	readonly failed?: string;
};

export type LookupProps = {
	readonly client: ReviewClient;
	readonly outline: Outline | undefined;
	readonly read: Read;
	readonly code: RefObject<CodeHandle | null>;
	readonly onSay: (say: string) => void;
	readonly onShow: (nav: Nav, inWindow: boolean) => void;
};

/** What a name is, in a card under it, and the way to where it is declared. */
export function useLookup({ client, outline, read, code, onSay, onShow }: LookupProps): {
	readonly card: ReactNode;
	/** Whether the command was for it. Any other one closes the card, and an answer that comes later is dropped. */
	readonly run: (command: Command) => boolean;
} {
	const { t } = useMessages(messages);
	const [card, setCard] = useState<Card>();
	const turn = useRef(0);
	const { here, now, lines, row } = read;
	const spot = `${here?.file} ${here?.side} ${here?.line} ${here?.at}`;
	const open = card?.at === spot ? card : undefined;

	const run = (command: Command) => {
		const mine = ++turn.current;
		setCard(undefined);
		if (command === "escape") return open !== undefined;
		if (command !== "hover" && command !== "definition" && command !== "peekDefinition") return false;
		if (here === undefined || outline === undefined) return true;
		if (here.file.startsWith(LIBRARY)) {
			onSay(t("inLibrary"));
			return true;
		}
		const word = nameAt(lines[indexOf(lines, here)]?.t ?? "", here.at);
		if (word === undefined) {
			onSay(t("noName"));
			return true;
		}
		const place = { path: here.file, side: here.side, line: here.line, at: word.from };
		const late = () => turn.current !== mine;
		if (command === "hover") {
			if (open !== undefined) return true;
			const { end, row: high, height, left } = code.current!.below(row);
			const style =
				end <= height / 2
					? { insetBlockStart: end, maxBlockSize: height - end - 8 }
					: { insetBlockEnd: height - end + high, maxBlockSize: end - high - 8 };
			const shown = { name: word.name, at: spot, style: { ...style, insetInlineStart: left } };
			setCard(shown);
			client.ask("hover", place).then(
				({ text }) => late() || setCard({ ...shown, text: text.replaceAll(RULE, "\n\n") }),
				({ message }: Error) => late() || setCard({ ...shown, failed: message }),
			);
			return true;
		}
		onSay(t("lookingUp", word.name));
		client.declared(place).then(
			(found) => {
				if (late()) return;
				if (found === undefined) return onSay(t("notDeclared", word.name));
				if (found.path === here.file && found.side === here.side && found.line === here.line)
					return onSay(t("declaredHere", word.name));
				if (found.library === true && found.text === undefined) return onSay(t("notRead", word.name, found.path));
				onShow(goTo(now, spotOf(outline, here, found), client.known().files), command === "peekDefinition");
			},
			({ message }: Error) => late() || onSay(message),
		);
		return true;
	};

	return {
		run,
		card:
			open === undefined ? null : (
				<section aria-label={t("hover", open.name)} className={css.hover} data-keep="" style={open.style}>
					{open.failed !== undefined ? (
						<p role="alert">{open.failed}</p>
					) : open.text === undefined ? (
						<output className={css.quiet}>{t("lookingUp", open.name)}</output>
					) : open.text === "" ? (
						<p className={css.quiet}>{t("nothingKnown", open.name)}</p>
					) : (
						<Markdown text={open.text} />
					)}
				</section>
			),
	};
}

/** Where a name is declared, in the function of the review that line is in, or in its whole file. */
function spotOf(outline: Outline, here: Spot, { path: file, side, line, at }: PlaceOfName): Spot {
	const { nodes, paths } = outline;
	const numbered = { k: "same", t: "", r: 0, ...(side === "head" ? { n: line } : { o: line }) } as const;
	const id = Object.keys(nodes).find((id) => nodes[id]!.file === file && isInside(numbered, nodes[id]));
	const shows = (path: number) =>
		paths[path]?.rows.some(({ node, chain }) => (chain ?? [node]).includes(id!)) === true;
	const path = id === undefined ? -1 : shows(here.path) ? here.path : paths.findIndex((_, i) => shows(i));
	const spot = path < 0 ? undefined : atNode(outline, id!, path);
	if (spot === undefined) return { path: -1, file, route: [], side, line, at, whole: true };
	const { on: _, ...known } = spot;
	return { ...known, side, line, at };
}
