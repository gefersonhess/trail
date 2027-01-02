import { Markdown } from "@earendil-works/elanor-markdown/react";
import type { EpochMs } from "@earendil-works/pi-roam/v1";
import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { TimeAgo } from "@earendil-works/pi-roam/v1/web/sessions";
import { type Ref, useImperativeHandle, useRef, useState } from "react";
import type { Draft, Kind, Thread, ThreadComment } from "../trail/review-messages.ts";
import { Suggested, TalkPrivately, useAsking } from "./agent.tsx";
import type { ReviewClient } from "./client.ts";
import { messages } from "./messages.ts";
import css from "./review.module.css";
import { TextBox, type TextBoxHandle } from "./text-box.tsx";
import { excerpt, hasSuggestion, KINDS, type Lines, lastOf, suggestion } from "./writing.ts";

/** What a box writes: a comment on lines, a change to one, or a reply. */
export type Writing =
	| { readonly what: "new"; readonly lines: Lines; readonly kind: Kind; readonly finding?: string }
	| { readonly what: "edit"; readonly draft: Draft }
	| { readonly what: "reply"; readonly thread: Thread };

/** Runs one thing at a time for trail, and keeps why it failed. */
export function useAsked() {
	const [busy, setBusy] = useState(false);
	const [error, setError] = useState<string>();
	const run = async (ask: () => Promise<unknown>): Promise<boolean> => {
		if (busy) return false;
		setBusy(true);
		setError(undefined);
		try {
			await ask();
			return true;
		} catch (failed) {
			setError((failed as Error).message);
			return false;
		} finally {
			setBusy(false);
		}
	};
	return { busy, error, run };
}

const keyOf = (writing: Writing): string => {
	if (writing.what === "edit") return writing.draft.id;
	if (writing.what === "reply") return writing.thread.id;
	const { path, side, line } = writing.lines;
	return `${path} ${side} ${line} ${lastOf(writing.lines)}`;
};

/** Puts a text in the box that is about to open, after what was typed there before. */
export function prefill(client: ReviewClient, writing: Writing, text: string): void {
	const typed = client.typed.get(keyOf(writing))?.trim() ?? "";
	client.typed.set(keyOf(writing), typed === "" || typed === text ? text : `${typed}\n\n${text}`);
}

export type ComposerProps = {
	readonly client: ReviewClient;
	readonly writing: Writing;
	/** Whether the review is of a pull request, where a comment can go out at once. */
	readonly onGitHub: boolean;
	readonly onDone: () => void;
	readonly onClose: () => void;
	readonly focus?: boolean;
	readonly ref?: Ref<TextBoxHandle>;
};

/** A box to write in, and what can become of the text. What was typed is kept when it closes. */
export function Composer({ client, writing, onGitHub, onDone, onClose, focus = false, ref }: ComposerProps) {
	const { t } = useMessages(messages);
	const key = keyOf(writing);
	const before = writing.what === "edit" ? writing.draft.body : "";
	const [body, setBody] = useState(client.typed.get(key) ?? before);
	const [kind, setKind] = useState<Kind>(
		writing.what === "reply" ? "note" : writing.what === "edit" ? writing.draft.kind : writing.kind,
	);
	const box = useRef<TextBoxHandle>(null);
	const { busy, error, run } = useAsked();
	const { ask, busy: isAsking, notice } = useAsking(client);
	const canAsk = writing.what === "new" && client.known().ai?.blocked === undefined;
	useImperativeHandle(ref, () => box.current!);

	const lines = writing.what === "reply" ? undefined : writing.what === "edit" ? writing.draft : writing.lines;
	const isReply = writing.what === "reply" || (writing.what === "edit" && writing.draft.thread !== undefined);
	const isAdrift = writing.what === "edit" && writing.draft.adrift === true;
	const code =
		lines?.side === "head" && !isReply && !isAdrift && !hasSuggestion(body)
			? excerpt(client.known().files[lines.path]?.lines ?? [], lines, 0).flatMap(({ line }) =>
					line.n === undefined ? [] : [line.t],
				)
			: [];
	const isEmpty = body.trim() === "";
	const isSame = writing.what === "edit" && body === before && kind === writing.draft.kind;

	const written = {
		...(writing.what === "new" ? writing.lines : {}),
		...(writing.what === "new" && writing.finding !== undefined ? { finding: writing.finding } : {}),
		...(writing.what === "edit" ? { id: writing.draft.id, leftOut: writing.draft.leftOut } : {}),
		...(writing.what === "reply" ? { thread: writing.thread.id } : {}),
		kind,
		body,
	};
	const finish = async (ask: () => Promise<unknown>) => {
		if (!(await run(ask))) return;
		client.typed.delete(key);
		onDone();
	};
	const keep = () => (isEmpty || isSame ? undefined : void finish(() => client.ask("draft", written)));
	const post = (resolve?: boolean) =>
		isEmpty || !onGitHub
			? undefined
			: void finish(() => client.ask("post", { ...written, ...(resolve === undefined ? {} : { resolve }) }));
	const suggest = () => {
		if (code.length > 0) box.current?.addLines(suggestion(code), 1);
	};
	const question = () => {
		if (isEmpty || !canAsk || writing.what !== "new") return;
		ask({ ...writing.lines, text: body }, () => {
			client.typed.delete(key);
			onDone();
		});
	};
	const typed = (name: string): boolean => {
		if (name === "ctrl+s") keep();
		else if (name === "ctrl+y") post();
		else if (name === "ctrl+g") suggest();
		else if (name === "ctrl+e" && canAsk) question();
		else if (name === "Tab" && !isReply) setKind(KINDS[(KINDS.indexOf(kind) + 1) % KINDS.length]!);
		else return false;
		return true;
	};
	const [keepName, postName] = {
		new: ["keepComment", "newThread"] as const,
		edit: ["save", "postNow"] as const,
		reply: ["keepForReview", "replyNow"] as const,
	}[writing.what];
	const keepButton = (
		<button
			data-main={writing.what === "reply" ? undefined : ""}
			disabled={busy || isEmpty || isSame}
			key="keep"
			onClick={keep}
			title={t("keepAbout")}
			type="button"
		>
			{t(keepName)} <kbd>ctrl+s</kbd>
		</button>
	);
	const postButton = onGitHub ? (
		<button
			data-main={writing.what === "reply" ? "" : undefined}
			disabled={busy || isEmpty}
			key="post"
			onClick={() => post()}
			title={t("postAbout")}
			type="button"
		>
			{t(postName)} <kbd>ctrl+y</kbd>
		</button>
	) : null;
	return (
		<div className={css.composer} data-keep="">
			<TextBox
				focus={focus}
				label={t(isReply ? "yourReply" : "yourComment")}
				onClose={onClose}
				onKey={typed}
				onText={(text) => {
					setBody(text);
					client.typed.set(key, text);
				}}
				placeholder={
					writing.what === "reply" ? t("replyTo", writing.thread.comments.at(-1)?.author ?? "") : t("writeComment")
				}
				ref={box}
				text={body}
			/>
			<div className={css.buttons}>
				{writing.what === "reply" ? [postButton, keepButton] : [keepButton, postButton]}
				{canAsk ? (
					<button disabled={isAsking || isEmpty} onClick={question} title={t("askAbout")} type="button">
						<span className={css.agent}>◆</span> {t("askAgent")} <kbd>ctrl+e</kbd>
					</button>
				) : null}
				{writing.what === "reply" && onGitHub && writing.thread.resolved !== true ? (
					<button disabled={busy || isEmpty} onClick={() => post(true)} type="button">
						{t("replyAndResolve")}
					</button>
				) : null}
				{isReply ? null : (
					<select
						aria-label={t("kind")}
						onChange={({ target }) => setKind(target.value as Kind)}
						title={t("kindAbout")}
						value={kind}
					>
						{KINDS.map((one) => (
							<option key={one} value={one}>
								{t(one)}
							</option>
						))}
					</select>
				)}
				{code.length === 0 ? null : (
					<button onClick={suggest} type="button">
						{t("suggestCode")} <kbd>ctrl+g</kbd>
					</button>
				)}
			</div>
			{notice}
			{error === undefined ? null : (
				<p className={css.problem} role="alert">
					{error}
				</p>
			)}
		</div>
	);
}

function Comment({ comment, viewer }: { readonly comment: ThreadComment; readonly viewer: string }) {
	const { t } = useMessages(messages);
	return (
		<article className={css.comment}>
			<header>
				<strong>{comment.author === viewer ? t("you") : comment.author}</strong>{" "}
				<TimeAgo at={Date.parse(comment.at) as EpochMs} />{" "}
				{/^https?:\/\//.test(comment.url) ? (
					<a href={comment.url} rel="noopener noreferrer" target="_blank">
						{t("onGitHub")}
					</a>
				) : null}
			</header>
			<Markdown text={comment.body} />
		</article>
	);
}

type MineProps = {
	readonly client: ReviewClient;
	readonly draft: Draft;
	readonly onGitHub: boolean;
	readonly editing: boolean;
	readonly onEdit: (editing: boolean) => void;
};

/** A comment or a reply of the person's that isn't sent yet. */
export function Mine({ client, draft, onGitHub, editing, onEdit }: MineProps) {
	const { t } = useMessages(messages);
	const { busy, error, run } = useAsked();
	return (
		<article className={css.comment}>
			<header>
				<strong>{t(draft.thread === undefined ? "yourComment" : "yourReply")}</strong>{" "}
				{t(draft.leftOut === true ? "leftOutOf" : "notSent")}
				{draft.thread === undefined ? <span data-kind={draft.kind}> · {t(draft.kind)}</span> : null}
				{draft.adrift === true ? ` · ${t("adrift")}` : ""}
			</header>
			{editing ? (
				<Composer
					client={client}
					focus
					onClose={() => onEdit(false)}
					onDone={() => onEdit(false)}
					onGitHub={onGitHub}
					writing={{ what: "edit", draft }}
				/>
			) : (
				<>
					<Markdown text={draft.body} />
					<div className={css.buttons}>
						<button onClick={() => onEdit(true)} type="button">
							{t("edit")} <kbd>ce</kbd>
						</button>
						<button
							disabled={busy}
							onClick={() => void run(() => client.ask("undraft", { ids: [draft.id] }))}
							type="button"
						>
							{t("drop")} <kbd>cd</kbd>
						</button>
					</div>
				</>
			)}
			{error === undefined ? null : <p className={css.problem}>{error}</p>}
		</article>
	);
}

export type TalkProps = {
	readonly client: ReviewClient;
	readonly thread: Thread;
	/** Starts with its reply box open. */
	readonly replying: boolean;
	readonly onReplying: (replying: boolean) => void;
	/** Opens the chat with the agent. */
	readonly onChat: () => void;
	/** Puts the cursor in the reply box. */
	readonly focus: boolean;
	readonly ref?: Ref<TextBoxHandle>;
};

/** A thread on GitHub, with the person's replies that are not sent yet. */
export function Talk({ client, thread, replying, onReplying, onChat, focus, ref }: TalkProps) {
	const { t } = useMessages(messages);
	const { threads, drafts, ai, about } = client.known();
	const box = useRef<TextBoxHandle>(null);
	useImperativeHandle(ref, () => ({
		focus: () => box.current?.focus(),
		addLines: (text, row) => box.current?.addLines(text, row),
	}));
	const [editing, setEditing] = useState<string>();
	const [sent, setSent] = useState(0);
	const suggested = ai?.findings.filter((one) => one.thread === thread.id && one.state === undefined) ?? [];
	/** Starts a reply with a text, for the person to edit. */
	const reply = (text: string) => {
		if (box.current !== null) return box.current.addLines(text, 0);
		prefill(client, { what: "reply", thread }, text);
		onReplying(true);
	};
	const replies = drafts?.drafts.filter((draft) => draft.thread === thread.id) ?? [];
	return (
		<div className={css.talk}>
			{thread.comments.map((comment) => (
				<Comment comment={comment} key={comment.id} viewer={threads?.viewer ?? ""} />
			))}
			{replies.map((draft) => (
				<Mine
					client={client}
					draft={draft}
					editing={editing === draft.id}
					key={draft.id}
					onEdit={(now) => setEditing(now ? draft.id : undefined)}
					onGitHub
				/>
			))}
			{replying ? (
				<Composer
					client={client}
					focus={focus}
					key={sent}
					onClose={() => onReplying(false)}
					onDone={() => {
						setSent(sent + 1);
						onReplying(false);
					}}
					onGitHub
					ref={box}
					writing={{ what: "reply", thread }}
				/>
			) : (
				<div className={css.buttons}>
					<button onClick={() => onReplying(true)} type="button">
						{t("reply")} <kbd>r</kbd>
					</button>
					<Resolve client={client} thread={thread} />
				</div>
			)}
			{suggested.map((finding) => (
				<Suggested client={client} finding={finding} key={finding.id} onEdit={({ text }) => reply(text)} />
			))}
			{ai === undefined || ai.blocked !== undefined ? null : (
				<>
					<TalkPrivately
						asked={ai.asked.filter((one) => one.thread === thread.id)}
						client={client}
						onChat={onChat}
						subject={{ thread: thread.id }}
						use={{ label: t("writeReply"), take: reply }}
					/>
					{about?.pull?.author !== undefined && about.pull.author === threads?.viewer ? (
						<FixThis client={client} onChat={onChat} thread={thread} />
					) : null}
				</>
			)}
		</div>
	);
}

/** Has the agent change the person's own pull request as a thread asks. */
function FixThis({ client, thread, onChat }: Pick<TalkProps, "client" | "thread" | "onChat">) {
	const { t } = useMessages(messages);
	const { ask, busy, notice } = useAsking(client);
	return (
		<>
			<div className={css.buttons}>
				<button
					disabled={busy}
					onClick={() => ask({ kind: "fix", thread: thread.id }, onChat)}
					title={t("fixAbout")}
					type="button"
				>
					<span className={css.agent}>◆</span> {t("fixThis")}
				</button>
			</div>
			{notice}
		</>
	);
}

/** Resolves a thread, or opens it again. */
export function Resolve({ client, thread }: Pick<TalkProps, "client" | "thread">) {
	const { t } = useMessages(messages);
	const { busy, error, run } = useAsked();
	return (
		<>
			<button
				disabled={busy}
				onClick={() =>
					void run(() => client.ask("resolve", { thread: thread.id, resolved: thread.resolved !== true }))
				}
				type="button"
			>
				{t(thread.resolved === true ? "reopen" : "resolve")} <kbd>x</kbd>
			</button>
			{error === undefined ? null : <span className={css.problem}>{error}</span>}
		</>
	);
}
