import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { type Ref, useImperativeHandle, useRef } from "react";
import type { Outline } from "../trail/review-messages.ts";
import type { ReviewClient } from "./client.ts";
import type { CodeHandle } from "./code.tsx";
import { type Command, PEEKS } from "./keys.ts";
import { useLookup } from "./lookup.tsx";
import { messages } from "./messages.ts";
import { type Files, fileName, nameOf, stopAt } from "./model.ts";
import { goTo, type Nav } from "./moves.ts";
import { Reading, useReading } from "./reading.tsx";
import css from "./review.module.css";
import { travel } from "./travel.ts";

export type WindowHandle = { readonly run: (command: Command, count: number | undefined) => void };

export type WindowProps = {
	readonly client: ReviewClient;
	readonly outline: Outline;
	readonly files: Files;
	readonly seen: ReadonlySet<string>;
	readonly nav: Nav;
	/** How far below the top of the code it starts. */
	readonly top: number;
	readonly onNav: (nav: Nav) => void;
	/** Puts what it shows on the main view. */
	readonly onOpen: () => void;
	readonly onClose: () => void;
	readonly ref: Ref<WindowHandle>;
};

/** Code of somewhere else in the review, over the code they are on, which stays as it is. Nothing in it counts as seen. */
export function Window({ client, outline, files, seen, nav, top, onNav, onOpen, onClose, ref }: WindowProps) {
	const { t } = useMessages(messages);
	const code = useRef<CodeHandle>(null);
	const read = useReading(outline, files, nav, false);
	const { now, here, rows, row, lines } = read;
	const lookup = useLookup({
		client,
		outline,
		read,
		code,
		onSay: (say) => onNav({ ...now, say }),
		onShow: (to) => onNav(to),
	});
	const run = (asked: Command, count: number | undefined) => {
		if (lookup.run(asked)) return;
		const command = PEEKS[asked] ?? asked;
		switch (command) {
			case "escape":
				return onClose();
			case "open":
				return onOpen();
			case "fold":
				return read.fold();
			case "unfold":
				return read.unfold(row);
			case "center":
				return code.current?.center(row);
			case "back":
				if (now.back.length <= 1) return onClose();
		}
		const screen = code.current?.shown() ?? [row, row];
		const to = travel(command, count, now, { outline, files, seen }, { lines, rows, row, split: false, screen });
		if (to === undefined) return onNav({ ...now, say: t("openFirst") });
		if (to.here === undefined) return onClose();
		onNav(to);
	};
	useImperativeHandle(ref, () => ({ run }));
	if (here === undefined) return null;
	const at = stopAt(outline, here);
	return (
		<section aria-label={t("window")} className={css.window} style={{ insetBlockStart: top }}>
			<div className={css.above}>
				<span className={css.route}>
					{here.node === undefined ? null : here.route.slice(0, -1).map((id) => `${nameOf(outline, id)} › `)}
					<strong>{here.node === undefined ? here.file : nameOf(outline, here.node)}</strong>
				</span>
				{here.node === undefined ? null : <span>{fileName(here.file)}</span>}
				<span>{at < 0 ? t("unchanged") : t("position", at + 1, outline.stops.length)}</span>
				<button aria-label={t("closeWindow")} onClick={onClose} tabIndex={-1} type="button">
					×
				</button>
			</div>
			{now.say === "" ? null : <output className={css.say}>{now.say}</output>}
			<div className={css.stage}>
				<Reading
					files={files}
					focused
					jumped={`${now.back.length} ${here.file} ${here.node} ${lines.length}`}
					label={t("windowCode")}
					onCursor={onNav}
					onNav={onNav}
					outline={outline}
					read={read}
					ref={code}
					seen={seen}
				/>
				{lookup.card}
			</div>
			<footer className={css.foot}>
				<button onClick={onOpen} tabIndex={-1} type="button">
					<kbd>⏎</kbd> {t("openHere")}
				</button>
				<button onClick={onClose} tabIndex={-1} type="button">
					<kbd>esc</kbd> {t("closeWindow")}
				</button>
				<span>
					<kbd>]s ]] [[</kbd> {t("moveOn")}
				</span>
				<button onClick={() => run("back", undefined)} tabIndex={-1} type="button">
					<kbd>ctrl+o</kbd> {t("stepBack")}
				</button>
			</footer>
		</section>
	);
}

/** What the main view shows once the window's place is opened there. */
export const opened = (main: Nav, window: Nav, files: Files): Nav => goTo(main, window.here, files);
