import { type Held, useAction, useMessages } from "@earendil-works/pi-roam/v1/web";
import { useEffect, useEffectEvent, useState } from "react";
import { messages } from "./messages.ts";
import type { Reviewer } from "./own.ts";
import css from "./trail.module.css";
import { Failure } from "./trail-app.tsx";
import { type Line, type Section, sections, unifiedLines } from "./unified.ts";

const LINES_PER_BLOCK = 200;
const LINE_HEIGHT_REM = 1.375;
const MARK = { same: " ", old: "-", new: "+" } as const;

type Props = {
	readonly reviewer: Held<typeof Reviewer>;
	readonly review: string;
	readonly path: string;
	readonly onOpenAgain: () => void;
};

export function FileDiffView({ reviewer, review, path, onOpenAgain }: Props) {
	const { t } = useMessages(messages);
	const action = useAction(reviewer);
	const [parts, setParts] = useState<readonly Section[]>();
	const load = useEffectEvent(async (current: () => boolean) => {
		const result = await action.overlap((ctx) => reviewer.plain.fileDiff({ review, path }, ctx));
		if (result.kind === "done" && current()) setParts(sections(unifiedLines(result.value)));
	});
	useEffect(() => {
		let current = true;
		void load(() => current);
		return () => {
			current = false;
		};
	}, []);

	if (action.error !== undefined) return <Failure text={action.error} onRetry={onOpenAgain} />;
	if (parts === undefined) return <p className={css.notice}>{t("loadingDiff")}</p>;
	if (parts.every((part) => part.folded)) return <p className={css.notice}>{t("noLines")}</p>;
	return (
		<div className={css.lines}>
			{parts.map(({ folded, lines }) => {
				const Part = folded ? Fold : Lines;
				return <Part key={keyOf(lines[0]!)} lines={lines} />;
			})}
		</div>
	);
}

const keyOf = (line: Line) => `${line.old} ${line.new}`;

function Fold({ lines }: { readonly lines: readonly Line[] }) {
	const { t } = useMessages(messages);
	const [shown, setShown] = useState(false);
	if (shown) return <Lines lines={lines} />;
	return (
		<button type="button" className={css.fold} onClick={() => setShown(true)}>
			{t("folded", lines.length)}
		</button>
	);
}

function Lines({ lines }: { readonly lines: readonly Line[] }) {
	const blocks = [];
	for (let at = 0; at < lines.length; at += LINES_PER_BLOCK) blocks.push(lines.slice(at, at + LINES_PER_BLOCK));
	return blocks.map((block) => (
		<div
			key={keyOf(block[0]!)}
			className={css.block}
			style={{ containIntrinsicBlockSize: `auto ${block.length * LINE_HEIGHT_REM}rem` }}
		>
			{block.map((line) => (
				<div key={keyOf(line)} className={css.line} data-kind={line.kind}>
					<span className={css.number}>{line.old}</span>
					<span className={css.number}>{line.new}</span>
					<span className={css.mark}>{MARK[line.kind]}</span>
					<code>
						{line.pieces.map((piece) => (piece.changed ? <b key={piece.start}>{piece.text}</b> : piece.text))}
					</code>
				</div>
			))}
		</div>
	));
}
