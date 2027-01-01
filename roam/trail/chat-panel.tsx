import { CodingApp } from "@earendil-works/pi-roam/v1/coding";
import { AgentConversation, SessionPresence } from "@earendil-works/pi-roam/v1/sessions";
import { useHeld, useMessages, usePreHold } from "@earendil-works/pi-roam/v1/web";
import { MainConversationOf, type MainConversationTold, NOT_TOLD } from "@earendil-works/pi-roam/v1/web/sessions";
import {
	AttachDrop,
	preHoldSessionComposer,
	SessionComposer,
	type SessionComposerHandle,
	SessionSideProvider,
	Transcript,
	TranscriptDock,
	useMarkRead,
} from "@earendil-works/pi-roam/v1/web/transcript";
import { type KeyboardEvent, useCallback, useEffect, useRef, useState } from "react";
import { messages } from "./messages.ts";
import { TrailPane } from "./own.web.ts";
import type { Chat } from "./screen-messages.ts";
import css from "./trail.module.css";

/** The session with Trail open beside its chat, as Pi Roam's coding app writes it. */
const inRoam = ({ pi, session }: Chat) => `/w/${pi}/${session}/-/~side/${TrailPane.part}?app=${CodingApp}`;

const NO_READ = [] as const;

export type ChatPanelProps = {
	readonly chat: Chat;
	/** Gives the keys back to trail. */
	readonly onBack: () => void;
	readonly onClose: () => void;
};

/** A session's own transcript and message box, beside trail. */
export function ChatPanel({ chat, onBack, onClose }: ChatPanelProps) {
	const { t } = useMessages(messages);
	const { session } = chat;
	const panel = useRef<HTMLElement>(null);
	const composer = useRef<SessionComposerHandle>(null);
	const [ready, setReady] = useState(false);
	const placed = useCallback((handle: SessionComposerHandle | null) => {
		composer.current = handle;
		setReady(handle !== null);
	}, []);
	const [{ main, agent }, setTold] = useState<MainConversationTold>(NOT_TOLD);
	const feed = useHeld(AgentConversation, main === undefined ? undefined : { session, conversation: main }, NO_READ);
	const preHold = usePreHold();
	useEffect(() => {
		if (main !== undefined) preHoldSessionComposer(preHold, session, main);
	}, [preHold, session, main]);
	const writes = main !== undefined && feed.kind === "ready" && feed.held.can.send !== undefined;
	const { onShown, error } = useMarkRead(session);
	useHeld(SessionPresence, { session }, NO_READ);

	useEffect(() => {
		// Pi Roam's handle focuses the box only when it puts words in it.
		if (chat.write && ready) panel.current?.querySelector<HTMLElement>('[role="textbox"]')?.focus();
	}, [chat, ready]);

	const keydown = (event: KeyboardEvent) => {
		if (event.key !== "Escape" || event.nativeEvent.isComposing) return;
		const element = event.target as Element;
		// A list or a dialog it opened takes Escape first.
		if (!panel.current?.contains(element) || element.closest('[aria-expanded="true"]') !== null) return;
		// Else Pi Roam's message box would stop the agent.
		event.preventDefault();
		event.stopPropagation();
		if (event.shiftKey) onClose();
		else onBack();
	};

	return (
		<section aria-label={chat.name} className={css.chat} onKeyDownCapture={keydown} ref={panel}>
			<header className={css.chatHead}>
				<strong>{chat.name}</strong>
				<a href={inRoam(chat)}>{t("chatInRoam")}</a>
				<button onClick={onBack} type="button">
					<kbd>esc</kbd> {t("chatBack")}
				</button>
				<button onClick={onClose} type="button">
					<kbd>⇧esc</kbd> {t("chatClose")}
				</button>
			</header>
			{error === undefined ? null : <p role="alert">{error}</p>}
			<MainConversationOf onTold={setTold} session={session} />
			{agent?.kind === "failed" || agent?.kind === "unavailable" ? (
				<p role="alert">{t("chatGone")}</p>
			) : (
				// What the chat opens, such as a file, has no area of its own here.
				<SessionSideProvider value={undefined}>
					<AttachDrop to={composer}>
						<Transcript
							conversation={main}
							onPickModel={writes ? () => composer.current?.pickModel() : undefined}
							onQuote={writes ? (quote) => composer.current?.quote(quote) : undefined}
							onShown={onShown}
							session={session}
						/>
						<TranscriptDock>
							{writes ? <SessionComposer conversation={main} key={main} ref={placed} session={session} /> : null}
						</TranscriptDock>
					</AttachDrop>
				</SessionSideProvider>
			)}
		</section>
	);
}
