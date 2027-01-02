import { Markdown } from "@earendil-works/elanor-markdown/react";
import type { SessionId } from "@earendil-works/pi-roam/v1";
import { AgentConversation } from "@earendil-works/pi-roam/v1/sessions";
import { useHeld, useMessages } from "@earendil-works/pi-roam/v1/web";
import { MainConversationOf, type MainConversationTold, NOT_TOLD } from "@earendil-works/pi-roam/v1/web/sessions";
import { type ReactNode, useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { Ai, Asked, AskKind, Finding } from "../trail/review-messages.ts";
import { answerTo, type Entry } from "./answers.ts";
import type { ReviewClient } from "./client.ts";
import { messages } from "./messages.ts";
import css from "./review.module.css";
import { TextBox } from "./text-box.tsx";
import type { Lines } from "./writing.ts";

/** What a question is about: lines, a thread, a comment of the person's or a finding; the whole change without any. */
export type Subject = Partial<Lines> & {
	readonly kind?: AskKind;
	readonly thread?: string;
	readonly draft?: string;
	readonly finding?: string;
	/** The id of a path to draw. */
	readonly route?: string;
	readonly text?: string;
};

/** Asks the agent, and the person first where others read its chat. */
export function useAsking(client: Pick<ReviewClient, "say">) {
	const { t } = useMessages(messages);
	const [busy, setBusy] = useState(false);
	const [error, setError] = useState<string>();
	const [held, setHeld] = useState<{ readonly subject: Subject; readonly onAsked: () => void }>();
	const send = async (subject: Subject, onAsked: () => void, othersMayRead: boolean) => {
		if (busy) return;
		setBusy(true);
		setError(undefined);
		setHeld(undefined);
		try {
			const { othersCanRead } = await client.say("question", {
				...subject,
				...(othersMayRead ? { othersMayRead } : {}),
			});
			if (othersCanRead === true) setHeld({ subject, onAsked });
			else onAsked();
		} catch (failed) {
			setError((failed as Error).message);
		} finally {
			setBusy(false);
		}
	};
	return {
		busy,
		ask: (subject: Subject, onAsked: () => void = () => {}) => void send(subject, onAsked, false),
		/** What became of the question, where it didn't just go. */
		notice:
			held !== undefined ? (
				<div className={css.buttons} role="alert">
					<span className={css.problem}>{t("othersRead")}</span>
					<button onClick={() => void send(held.subject, held.onAsked, true)} type="button">
						{t("sendAnyway")}
					</button>
					<button onClick={() => setHeld(undefined)} type="button">
						{t("dontSend")}
					</button>
				</div>
			) : error !== undefined ? (
				<p className={css.problem} role="alert">
					{error}
				</p>
			) : null,
	};
}

/** Lets a host's code go to the person's agent, which only they can decide. */
export function Blocked({
	client,
	ai,
}: {
	readonly client: { readonly ask: (method: "allow", params: object) => Promise<unknown> };
	readonly ai: Pick<Ai, "blocked" | "canAllow">;
}) {
	const { t } = useMessages(messages);
	const [error, setError] = useState<string>();
	if (ai.blocked === undefined) return null;
	const allow = () =>
		void client.ask("allow", {}).then(
			() => setError(undefined),
			(failed: Error) => setError(failed.message),
		);
	return (
		<div className={css.buttons}>
			<span className={css.problem}>{error ?? ai.blocked}</span>
			{ai.canAllow === true ? (
				<button onClick={allow} type="button">
					{t("allowAgent")}
				</button>
			) : null}
		</div>
	);
}

/** Brings the agent's answers from its chat to the review, while any is missing. */
export function Listening({ client }: { readonly client: ReviewClient }) {
	const { ai, chat } = useSyncExternalStore(client.subscribe, client.known);
	const waiting = ai?.asked.filter(isWaiting) ?? [];
	const isLost = waiting.length > 0 && chat === undefined && ai?.blocked === undefined;
	useEffect(() => {
		// A page that was away knows the question, but not the session of its chat.
		if (isLost) client.say("chat", {}).catch(() => {});
	}, [client, isLost]);
	return waiting.length === 0 || chat === undefined ? null : (
		<Answers client={client} key={chat} session={chat} waiting={waiting} />
	);
}

const isWaiting = ({ answer, failed }: Asked) => answer === undefined && failed !== true;
const VIEW = ["view"] as const;
/** A question that was just sent may not be in the chat yet. */
const LOST_MS = 5_000;

type View = {
	readonly entries: readonly Entry[];
	readonly docs: {
		readonly "pi.live"?: { readonly run?: unknown };
		readonly "pi.inbox"?: { readonly items?: readonly unknown[] };
	};
};
type AnswersProps = {
	readonly client: ReviewClient;
	readonly session: SessionId;
	readonly waiting: readonly Asked[];
};

function Answers({ client, session, waiting }: AnswersProps) {
	const [{ main }, setTold] = useState<MainConversationTold>(NOT_TOLD);
	const feed = useHeld(AgentConversation, main === undefined ? undefined : { session, conversation: main }, VIEW);
	const view = feed.kind === "ready" ? (feed.held.data.view as View | null) : null;
	const told = useRef(new Set<string>());
	useEffect(() => {
		if (view === null) return;
		const { "pi.live": live, "pi.inbox": inbox } = view.docs;
		const isRunning = live?.run !== undefined || (inbox?.items?.length ?? 0) > 0;
		const tell = (id: string, answer: object) => {
			if (told.current.has(id)) return;
			told.current.add(id);
			client.ask("answered", { id, ...answer }).catch(() => told.current.delete(id));
		};
		const timers = waiting.flatMap(({ id }) => {
			const answer = answerTo(view.entries, id, isRunning);
			if (answer === undefined) return [];
			if ("failed" in answer) return [setTimeout(() => tell(id, answer), LOST_MS)];
			tell(id, answer);
			return [];
		});
		return () => timers.forEach(clearTimeout);
	}, [client, view, waiting]);
	return <MainConversationOf onTold={setTold} session={session} />;
}

/** What only the person sees: the frame around everything between them and the agent. */
export function Private({ title, children }: { readonly title: string; readonly children: ReactNode }) {
	const { t } = useMessages(messages);
	return (
		<section aria-label={title} className={css.private}>
			<header>
				<strong>
					<span className={css.agent}>◆</span> {title}
				</strong>{" "}
				{t("onlyYou")}
			</header>
			{children}
		</section>
	);
}

export type QuickProps = {
	readonly client: ReviewClient;
	readonly asked: Asked;
	readonly title: string;
	/** Opens the chat beside the review, where there is room for one. */
	readonly onChat: () => void;
	/** Takes the answer along into something for GitHub, which the person edits first. */
	readonly use?: { readonly label: string; readonly take: (text: string) => void };
};

/** A question to the agent with its answer, right where it was asked. */
export function Quick({ client, asked, title, onChat, use }: QuickProps) {
	const { t } = useMessages(messages);
	const [more, setMore] = useState(false);
	const { id, answer, failed, deeper, question } = asked;
	const forget = () => void client.ask("forget", { id }).catch(() => {});
	const goDeeper = () => {
		if (deeper !== true) void client.ask("deeper", { id }).catch(() => {});
		onChat();
	};
	if (deeper === true) {
		return (
			<p className={css.deeper}>
				<button onClick={onChat} type="button">
					<span className={css.agent}>◆</span> {question} <span className={css.quiet}>{t("continued")}</span>
				</button>{" "}
				<button aria-label={t("dismiss")} onClick={forget} title={t("dismiss")} type="button">
					×
				</button>
			</p>
		);
	}
	return (
		<Private title={title}>
			<p className={css.question}>{question}</p>
			{answer !== undefined ? (
				<Markdown text={answer} />
			) : (
				<output className={css.quiet}>{t(failed === true ? "noAnswer" : "answering")}</output>
			)}
			{more ? (
				<AskBox client={client} onDone={() => setMore(false)} subject={subjectOf(asked)} />
			) : (
				<div className={css.buttons}>
					{answer === undefined || use === undefined ? null : (
						<button data-main="" onClick={() => use.take(answer)} type="button">
							{use.label}
						</button>
					)}
					<button onClick={() => setMore(true)} type="button">
						{t("askAnother")}
					</button>
					<button onClick={goDeeper} type="button">
						{t("goDeeper")}
					</button>
					<button onClick={forget} type="button">
						{t("dismiss")}
					</button>
				</div>
			)}
		</Private>
	);
}

const subjectOf = ({ path, side, line, endLine, thread }: Asked): Subject =>
	thread === undefined ? { path, side, line, endLine } : { thread };

type AskBoxProps = {
	readonly client: ReviewClient;
	readonly subject: Subject;
	readonly onDone: () => void;
};

/** A box for a question to the agent. */
export function AskBox({ client, subject, onDone }: AskBoxProps) {
	const { t } = useMessages(messages);
	const [text, setText] = useState("");
	const { ask, busy, notice } = useAsking(client);
	const isEmpty = text.trim() === "";
	const send = () => (isEmpty ? undefined : ask({ ...subject, text }, onDone));
	return (
		<div className={css.composer} data-keep="">
			<TextBox
				focus
				label={t("yourQuestion")}
				onClose={onDone}
				onKey={(name) => {
					if (name !== "ctrl+e") return false;
					send();
					return true;
				}}
				onText={setText}
				placeholder={t("writeQuestion")}
				text={text}
			/>
			<div className={css.buttons}>
				<button data-main="" disabled={busy || isEmpty} onClick={send} title={t("askAbout")} type="button">
					{t("askAgent")} <kbd>ctrl+e</kbd>
				</button>
				<button onClick={onDone} type="button">
					{t("close")}
				</button>
			</div>
			{notice}
		</div>
	);
}

export type SuggestedProps = {
	readonly client: ReviewClient;
	readonly finding: Finding;
	/** Writes it over as a comment or a reply of the person's. */
	readonly onEdit: (finding: Finding) => void;
};

/** What `finding` is as a comment, or a reply, that waits for the review. */
export const keptAs = ({ id, kind, text, thread, path, line, endLine }: Finding) => ({
	finding: id,
	kind,
	body: text,
	...(thread === undefined ? { path, side: "head", line, ...(endLine === undefined ? {} : { endLine }) } : { thread }),
});

/** Whether a finding can become a comment: GitHub puts one on a line, or under another. */
export const hasPlace = ({ line, thread }: Finding) => line !== undefined || thread !== undefined;

/** Something the agent found, until the person makes it a comment of theirs or drops it. */
export function Suggested({ client, finding, onEdit }: SuggestedProps) {
	const { t } = useMessages(messages);
	const [error, setError] = useState<string>();
	const [asking, setAsking] = useState(false);
	const { id, kind, text, checked, state } = finding;
	const tell = (method: "draft" | "finding", params: object) =>
		void client.ask(method, params).then(
			() => setError(undefined),
			(failed: Error) => setError(failed.message),
		);
	return (
		<Private title={t("suggestedComment")}>
			<p>
				<span data-kind={kind}>{t(kind)}</span>
				{state === undefined ? null : <span className={css.quiet}> · {t(state)}</span>}
			</p>
			<Markdown text={text} />
			{checked === undefined ? null : <p className={css.quiet}>{t("checked", checked)}</p>}
			{asking ? (
				<AskBox client={client} onDone={() => setAsking(false)} subject={{ finding: id }} />
			) : (
				<div className={css.buttons}>
					{state === undefined && hasPlace(finding) ? (
						<>
							<button data-main="" onClick={() => tell("draft", keptAs(finding))} type="button">
								{t("keep")}
							</button>
							<button onClick={() => onEdit(finding)} type="button">
								{t("edit")}
							</button>
						</>
					) : null}
					{state === "kept" ? null : (
						<button
							onClick={() => tell("finding", { id, state: state === undefined ? "dismissed" : "" })}
							type="button"
						>
							{t(state === undefined ? "discard" : "putBackFinding")}
						</button>
					)}
					<button onClick={() => setAsking(true)} type="button">
						{t("askAboutThis")}
					</button>
				</div>
			)}
			{error === undefined ? null : (
				<p className={css.problem} role="alert">
					{error}
				</p>
			)}
		</Private>
	);
}

export type TalkPrivatelyProps = {
	readonly client: ReviewClient;
	readonly asked: readonly Asked[];
	readonly subject: Subject;
	readonly use: NonNullable<QuickProps["use"]>;
	readonly onChat: () => void;
};

/** What the person and the agent said about a thread or a comment, and a button to ask more. */
export function TalkPrivately({ client, asked, subject, use, onChat }: TalkPrivatelyProps) {
	const { t } = useMessages(messages);
	const [asking, setAsking] = useState(false);
	return (
		<>
			{asked.map((one) => (
				<Quick asked={one} client={client} key={one.id} onChat={onChat} title={t("youAndAgent")} use={use} />
			))}
			{asking ? (
				<Private title={t("youAndAgent")}>
					<AskBox client={client} onDone={() => setAsking(false)} subject={subject} />
				</Private>
			) : asked.length > 0 ? null : (
				<div className={css.buttons}>
					<button onClick={() => setAsking(true)} type="button">
						<span className={css.agent}>◆</span> {t("askAboutThis")}
					</button>
				</div>
			)}
		</>
	);
}
