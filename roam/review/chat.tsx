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
import {
	type KeyboardEvent,
	useCallback,
	useEffect,
	useEffectEvent,
	useRef,
	useState,
	useSyncExternalStore,
} from "react";
import type { Finding } from "../trail/review-messages.ts";
import { show } from "../trail/suggestions.ts";
import { keptAs } from "./agent.tsx";
import type { Known, ReviewClient } from "./client.ts";
import { messages } from "./messages.ts";
import css from "./review.module.css";
import type { Lines } from "./writing.ts";

const NO_READ = [] as const;

/** Lines that go into the chat's message box. */
export type AskedAbout = Lines & { readonly name: string; readonly code: string };

export type ChatProps = {
	readonly client: Pick<ReviewClient, "subscribe" | "say"> & { readonly known: () => Pick<Known, "chat"> };
	readonly name: string;
	/** A new one each time the chat is asked for. */
	readonly asked: { readonly about?: AskedAbout };
	/** Gives the keys back to the review. */
	readonly onBack: () => void;
	readonly onClose: () => void;
};

/** The review's chat beside it: Pi Roam's own transcript and message box. */
export function Chat({ client, name, asked, onBack, onClose }: ChatProps) {
	const { t } = useMessages(messages);
	const { chat } = useSyncExternalStore(client.subscribe, client.known);
	const [error, setError] = useState<string>();
	const panel = useRef<HTMLElement>(null);
	const isMissing = chat === undefined;
	useEffect(() => {
		if (isMissing) client.say("chat", {}).catch((failed: Error) => setError(failed.message));
	}, [client, isMissing]);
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
		<section
			aria-label={name}
			className={css.chat}
			data-roam=""
			data-keep=""
			onKeyDown={(event) => event.stopPropagation()}
			onKeyDownCapture={keydown}
			ref={panel}
		>
			<header>
				<strong>{name}</strong>
				{chat === undefined ? null : <a href={`/at/w/${chat}?app=${CodingApp}`}>{t("chatInRoam")}</a>}
				<button onClick={onClose} type="button">
					{t("close")} <kbd>⇧esc</kbd>
				</button>
			</header>
			{error !== undefined ? <p role="alert">{error}</p> : null}
			{chat === undefined ? (
				error === undefined ? (
					<output>{t("chatOpening")}</output>
				) : null
			) : (
				<Talking about={asked} key={chat} panel={panel} session={chat} />
			)}
		</section>
	);
}

type TalkingProps = {
	readonly session: NonNullable<ReturnType<ReviewClient["known"]>["chat"]>;
	readonly about: ChatProps["asked"];
	readonly panel: { readonly current: HTMLElement | null };
};

function Talking({ session, about, panel }: TalkingProps) {
	const { t } = useMessages(messages);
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
		if (!ready) return;
		// Pi Roam's handle focuses the box only when it puts words in it.
		if (about.about === undefined) panel.current?.querySelector<HTMLElement>('[role="textbox"]')?.focus();
		else composer.current?.quote({ kind: "text", markdown: quoteOf(about.about) });
	}, [about, panel, ready]);
	if (agent?.kind === "failed" || agent?.kind === "unavailable") return <p role="alert">{t("chatGone")}</p>;
	return (
		<>
			{error === undefined ? null : <p role="alert">{error}</p>}
			<MainConversationOf onTold={setTold} session={session} />
			{/* What the chat opens, such as a file, has no area of its own here. */}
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
		</>
	);
}

function quoteOf({ name, path, line, endLine = line, side, code }: AskedAbout): string {
	let fence = "```";
	while (code.includes(fence)) fence += "`";
	const where = `${path}:${line}${endLine > line ? `-${endLine}` : ""}${side === "base" ? " (before the change)" : ""}`;
	return `**${name}** (${where})\n\n${fence}\n${code}\n${fence}`;
}

/** Lets the cards of suggested comments in the review's chat be answered there. */
export function useSuggestions(client: ReviewClient, onEdit: (finding: Finding) => void): void {
	const { ai, chat } = useSyncExternalStore(client.subscribe, client.known);
	const findings = ai?.findings;
	const edit = useEffectEvent(onEdit);
	useEffect(() => {
		if (chat === undefined || findings === undefined) return;
		const states = { kept: "kept", dismissed: "discarded" } as const;
		show(chat, {
			suggestions: findings.map(({ id, path, text, state }) => ({
				id,
				path,
				text,
				state: state === undefined ? "open" : states[state],
			})),
			send: ({ finding: said }) => {
				const finding = findings.find(({ id }) => id === said?.id);
				if (finding === undefined || said === undefined) return;
				if (said.do === "edit") edit(finding);
				else if (said.do === "keep") void client.ask("draft", keptAs(finding)).catch(() => {});
				else void client.ask("finding", { id: finding.id, state: "dismissed" }).catch(() => {});
			},
		});
		return () => show(chat, undefined);
	}, [client, chat, findings]);
}
