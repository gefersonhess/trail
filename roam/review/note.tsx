import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { useState } from "react";
import type { Note } from "../trail/review-messages.ts";
import type { ReviewClient } from "./client.ts";
import { messages } from "./messages.ts";
import css from "./review.module.css";
import { useAsked } from "./talk.tsx";
import { TextBox } from "./text-box.tsx";
import type { Lines } from "./writing.ts";

type NoteBoxProps = {
	readonly client: ReviewClient;
	readonly lines: Lines;
	readonly note: Note | undefined;
	readonly onClose: () => void;
};

/** A note on a line that only the person sees. Saving it empty deletes it. */
export function NoteBox({ client, lines, note, onClose }: NoteBoxProps) {
	const { t } = useMessages(messages);
	const key = `note ${note?.id ?? `${lines.path} ${lines.side} ${lines.line}`}`;
	const [body, setBody] = useState(client.typed.get(key) ?? note?.body ?? "");
	const { busy, error, run } = useAsked();
	const save = async (text: string) => {
		if (note === undefined && text.trim() === "") return onClose();
		if (!(await run(() => client.ask("note", { ...(note === undefined ? lines : { id: note.id }), body: text }))))
			return;
		client.typed.delete(key);
		onClose();
	};
	return (
		<div className={css.composer} data-keep="">
			<TextBox
				focus
				label={t("yourNote")}
				onClose={onClose}
				onKey={(name) => {
					if (name !== "ctrl+s") return false;
					void save(body);
					return true;
				}}
				onText={(text) => {
					setBody(text);
					client.typed.set(key, text);
				}}
				placeholder={t("yourNote")}
				text={body}
			/>
			<div className={css.buttons}>
				<button data-main="" disabled={busy} onClick={() => void save(body)} type="button">
					{t("save")} <kbd>ctrl+s</kbd>
				</button>
				{note === undefined ? null : (
					<button disabled={busy} onClick={() => void save("")} type="button">
						{t("deleteNote")}
					</button>
				)}
				<span className={css.size}>{t(note?.gone === true ? "noteGone" : "onlyYou")}</span>
			</div>
			{error === undefined ? null : (
				<p className={css.problem} role="alert">
					{error}
				</p>
			)}
		</div>
	);
}
