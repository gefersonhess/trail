import { Markdown } from "@earendil-works/elanor-markdown/react";
import type { EpochMs } from "@earendil-works/pi-roam/v1";
import { type Held, useAction, useMessages } from "@earendil-works/pi-roam/v1/web";
import { TimeAgo } from "@earendil-works/pi-roam/v1/web/sessions";
import { type KeyboardEvent, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { Blocked, useAsking } from "../review/agent.tsx";
import { Chat } from "../review/chat.tsx";
import { KeyPage } from "../review/key-page.tsx";
import look from "../review/review.module.css";
import { firstWords, List, usePicked } from "../review/section.tsx";
import { useAsked } from "../review/talk.tsx";
import { TextBox } from "../review/text-box.tsx";
import css from "./discussion.module.css";
import { DiscussionClient } from "./discussion-client.ts";
import { type Command, KEYS, press } from "./discussion-keys.ts";
import type { DiscussionComment, DiscussionDraft, DiscussionThread, GitHubDiscussion } from "./discussion-messages.ts";
import type { ListPull } from "./list-messages.ts";
import { messages } from "./messages.ts";
import type { MyTrail } from "./own.ts";
import { tabId } from "./tab.ts";

type PageProps = {
	readonly mine: Held<typeof MyTrail>;
	readonly of: Pick<ListPull, "host" | "repo" | "number" | "title">;
	readonly onBack: () => void;
};

/** A GitHub discussion, to read and to answer. */
export function DiscussionPage({ mine, of, onBack }: PageProps) {
	const { t } = useMessages(messages);
	const action = useAction(mine);
	const { host, repo, number } = of;
	const [client] = useState(
		() =>
			new DiscussionClient(
				(ctx) =>
					mine.plain.review({ tab: `${tabId()}-discussion`, target: { discussion: { host, repo, number } } }, ctx),
				action.overlap,
			),
	);
	useEffect(() => {
		client.start();
		return () => client.stop();
	}, [client]);
	const { link, error, discussion } = useSyncExternalStore(client.subscribe, client.known);
	const ended = link === "moved" ? t("discussionMoved") : link === "ended" ? (error ?? t("ended")) : undefined;
	if (ended === undefined && discussion?.read === true)
		return <Discussion client={client} discussion={discussion} number={number} onBack={onBack} repo={repo} />;
	return (
		<div className={`${look.look} ${look.review}`}>
			<div className={look.wait} role={ended === undefined ? "status" : "alert"}>
				<p>{ended ?? discussion?.problem ?? t("readingDiscussion")}</p>
				<button onClick={onBack} type="button">
					{t("backToList")}
				</button>
			</div>
		</div>
	);
}

/** What a box is open on: a draft to change, a reply in a thread, or a comment that starts one. */
type Writing = { readonly draft?: string; readonly thread?: string; readonly start: string };
const keyOf = ({ draft, thread }: Writing) => draft ?? thread ?? "new";

type DiscussionProps = {
	readonly client: DiscussionClient;
	readonly discussion: GitHubDiscussion;
	readonly repo: string;
	readonly number: number;
	readonly onBack: () => void;
};

function Discussion({ client, discussion, repo, number, onBack }: DiscussionProps) {
	const { t } = useMessages(messages);
	const { threads, drafts, ai, locked = false, sending, problem } = discussion;
	/** What was new when it opened stays listed as new while it is read. */
	const [fresh] = useState(() => new Set(threads.filter(({ unread }) => unread > 0).map(({ id }) => id)));
	const isNew = ({ id, unread }: DiscussionThread) => unread > 0 || fresh.has(id);
	const body: DiscussionThread = { id: "", unread: 0, comments: [] };
	const groups = [
		{ group: "theDiscussion", items: [body] },
		{ group: "newComments", items: threads.filter(isNew) },
		{ group: "readComments", items: threads.filter((one) => !isNew(one)) },
	].filter(({ items }) => items.length > 0);
	const { picked, pick, move } = usePicked<DiscussionThread>(groups);
	const thread = picked === undefined || picked.id === "" ? undefined : picked;
	const [inside, setInside] = useState<number>();
	const [writing, setWriting] = useState<Writing>();
	const [chat, setChat] = useState<object>();
	const [typed, setTyped] = useState("");
	const [help, setHelp] = useState(false);
	const [copied, setCopied] = useState(false);
	const { busy, error, run } = useAsked();
	const { ask, busy: isAsking, notice } = useAsking(client);
	const root = useRef<HTMLDivElement>(null);
	const talk = useRef<HTMLElement>(null);
	const focus = () => root.current?.focus({ preventScroll: true });
	useEffect(() => root.current?.focus({ preventScroll: true }), []);

	const threadId = thread?.id ?? "";
	const unread = thread?.unread ?? 0;
	useEffect(() => {
		if (threadId === "" || unread > 0) void client.ask("read", { thread: threadId }).catch(() => {});
	}, [client, threadId, unread]);

	const comment = thread?.comments[Math.min(inside ?? 0, thread.comments.length - 1)];
	const here = drafts.filter((draft) => (draft.thread ?? "") === threadId);
	const mine = here.at(-1);
	const toSend = drafts.filter(({ suggested }) => suggested !== true).length;

	const goTo = (id: string) => {
		pick(id);
		setInside(undefined);
		setWriting(undefined);
	};
	const write = (next: Omit<Writing, "start">, start = "") => {
		if (locked) return;
		const quote = quotedIn(root.current);
		setWriting({ ...next, start: start === "" ? quote : `${start} ${quote}` });
	};
	const reply = (to: DiscussionComment | undefined) => {
		if (thread === undefined) return write({});
		// GitHub nests replies once, so an answer to one of them says whom it is for.
		const isReply = to !== undefined && to.id !== thread.comments[0]?.id;
		write({ thread: thread.id }, isReply ? `@${to.author}` : "");
	};
	const edit = (draft: DiscussionDraft) => setWriting({ draft: draft.id, start: draft.body });
	const suggest = () => {
		if (ai.blocked === undefined && !isAsking)
			ask(thread === undefined ? {} : { thread: thread.id }, () => setChat(chat ?? {}));
	};
	const markAnswer = () => {
		if (thread?.canAnswer === true)
			void run(() => client.ask("answer", { thread: thread.id, answer: thread.answer !== true }));
	};
	const copy = (text: string) => {
		void navigator.clipboard?.writeText(text).then(() => setCopied(true));
	};
	const url = comment?.url ?? discussion.url;

	const doIt = (command: Command) => {
		setCopied(false);
		if (help) {
			setHelp(false);
			if (command === "back" || command === "keys") return;
		}
		switch (command) {
			case "keys":
				return setHelp(true);
			case "down":
			case "up":
			case "top":
			case "bottom": {
				const last = (thread?.comments.length ?? 0) - 1;
				if (inside !== undefined) {
					const to = { down: inside + 1, up: inside - 1, top: 0, bottom: last }[command];
					return setInside(Math.min(Math.max(to, 0), last));
				}
				setWriting(undefined);
				return void move(command);
			}
			case "nextNew": {
				const all = groups.flatMap(({ items }) => items);
				const at = all.findIndex(({ id }) => id === threadId);
				const next = [...all.slice(at + 1), ...all.slice(0, at)].find((one) => one.unread > 0);
				return next === undefined ? undefined : goTo(next.id);
			}
			case "enter":
				return thread === undefined ? undefined : setInside(inside ?? 0);
			case "halfDown":
			case "halfUp":
				return void talk.current?.scrollBy({
					top: (command === "halfDown" ? 0.5 : -0.5) * talk.current.clientHeight,
				});
			case "reply":
				return reply(inside === undefined ? thread?.comments[0] : comment);
			case "comment":
				goTo("");
				return write({});
			case "edit":
				return mine === undefined ? undefined : edit(mine);
			case "drop":
				return mine === undefined ? undefined : void run(() => client.ask("undraft", { ids: [mine.id] }));
			case "send":
				return toSend === 0 ? undefined : void run(() => client.ask("send", {}));
			case "answer":
				return markAnswer();
			case "suggest":
				return suggest();
			case "chat":
				return setChat(chat === undefined && ai.blocked === undefined ? {} : undefined);
			case "copy":
				return copy(comment?.body ?? discussion.body);
			case "link":
				return copy(url);
			case "github":
				if (isLink(url)) window.open(url, "_blank", "noopener,noreferrer");
				return;
			case "refresh":
				return void run(() => client.ask("refresh", {}));
			case "out":
				return setInside(undefined);
			case "back":
				return inside === undefined ? onBack() : setInside(undefined);
		}
	};
	const keydown = (event: KeyboardEvent) => {
		const on = event.target as Element;
		if (event.nativeEvent.isComposing || on.closest("textarea, input") !== null) return;
		if (event.key === "Enter" && on.closest("button, a") !== null) return;
		const pressed = press(typed, event.nativeEvent);
		if (pressed === undefined) return;
		event.preventDefault();
		setTyped(pressed.typed);
		if ("command" in pressed) doIt(pressed.command);
	};

	const close = () => {
		setWriting(undefined);
		focus();
	};
	const box = (on: Writing) => <Box client={client} key={keyOf(on)} locked={locked} onClose={close} writing={on} />;
	const draftsHere = (
		<>
			{here.map((draft) =>
				writing?.draft === draft.id ? (
					<div key={draft.id}>{box(writing)}</div>
				) : (
					<Mine
						busy={busy}
						draft={draft}
						key={draft.id}
						onDrop={() => void run(() => client.ask("undraft", { ids: [draft.id] }))}
						onEdit={() => edit(draft)}
						onKeep={() => void run(() => client.ask("draft", { id: draft.id, body: draft.body }))}
					/>
				),
			)}
			{writing !== undefined && writing.draft === undefined && (writing.thread ?? "") === threadId
				? box(writing)
				: null}
			<div className={look.buttons}>
				{locked || writing !== undefined ? null : (
					<button onClick={() => reply(comment)} type="button">
						{t(thread === undefined ? "writeComment" : "reply")} <kbd>{thread === undefined ? "c" : "r"}</kbd>
					</button>
				)}
				{thread?.canAnswer === true ? (
					<button disabled={busy} onClick={markAnswer} type="button">
						{t(thread.answer === true ? "notTheAnswer" : "markAnswer")} <kbd>x</kbd>
					</button>
				) : null}
				{locked || ai.blocked !== undefined ? null : (
					<button disabled={isAsking} onClick={suggest} title={t("suggestAnswerAbout")} type="button">
						<span className={look.agent}>◆</span> {t("suggestAnswer")} <kbd>a</kbd>
					</button>
				)}
			</div>
			{notice}
			{locked ? null : <Blocked ai={ai} client={client} />}
			{error === undefined ? null : (
				<p className={look.problem} role="alert">
					{error}
				</p>
			)}
		</>
	);
	const answer = threads.find((one) => one.answer === true);
	return (
		// biome-ignore lint/a11y/noStaticElementInteractions: the keys are for everything in the discussion.
		<div
			className={`${look.look} ${look.review}`}
			onKeyDown={keydown}
			ref={root}
			// biome-ignore lint/a11y/noNoninteractiveTabindex: it takes the keys.
			tabIndex={0}
		>
			<header className={look.head}>
				<button onClick={onBack} type="button">
					{t("backToList")}
				</button>
				<strong>
					¶{number} {discussion.title}
				</strong>
				<span className={look.busy}>
					{repo} · {discussion.category}
					{locked ? ` · ${t("locked")}` : ""}
					{discussion.closed === true ? ` · ${t("closed")}` : ""}
				</span>
				{ai.blocked === undefined ? (
					<button aria-pressed={chat !== undefined} onClick={() => doIt("chat")} type="button">
						{t("chat")} <kbd>A</kbd>
					</button>
				) : null}
				<button
					data-main={toSend === 0 ? undefined : ""}
					disabled={toSend === 0 || sending || locked}
					onClick={() => doIt("send")}
					type="button"
				>
					{t(sending ? "sendingDrafts" : "sendDrafts", toSend)} <kbd>S</kbd>
				</button>
			</header>
			{problem === undefined ? null : (
				<p className={look.problem} role="alert">
					{problem}
				</p>
			)}
			<div className={look.body}>
				<div className={`${look.section} ${css.section}`}>
					<List
						groups={groups}
						none=""
						onPick={goTo}
						picked={threadId}
						row={(one) =>
							one.id === ""
								? { name: discussion.author, end: null, text: firstWords(discussion.body) }
								: {
										name: one.comments[0]?.author ?? "",
										end: <ThreadEnd drafts={drafts} thread={one} />,
										text: firstWords(one.comments[0]?.body ?? ""),
									}
						}
						title={t("threadsTitle")}
					/>
					<section
						aria-label={discussion.title}
						className={`${look.detail} ${css.opening}`}
						data-beside={thread === undefined ? undefined : ""}
						ref={thread === undefined ? talk : undefined}
					>
						<article className={look.comment}>
							<header>
								<strong>{discussion.author}</strong> <TimeAgo at={Date.parse(discussion.at) as EpochMs} />
								{discussion.labels?.map((label) => (
									<span key={label}> · {label}</span>
								))}
							</header>
							{answer === undefined ? null : (
								<button className={css.answer} onClick={() => goTo(answer.id)} type="button">
									✓ {t("answeredBy", answer.comments[0]?.author ?? "")}
								</button>
							)}
							<Markdown text={discussion.body} />
						</article>
						{thread === undefined ? draftsHere : null}
					</section>
					{thread === undefined ? null : (
						<section
							aria-label={firstWords(thread.comments[0]?.body ?? "")}
							className={look.detail}
							key={thread.id}
							ref={talk}
						>
							<div className={look.talk}>
								{thread.comments.map((one, i) => (
									<Comment
										comment={one}
										isAnswer={i === 0 && thread.answer === true}
										key={one.id}
										now={inside === i}
										onReply={locked ? undefined : () => reply(one)}
										viewer={discussion.viewer}
									/>
								))}
							</div>
							{draftsHere}
						</section>
					)}
				</div>
				{chat === undefined ? null : (
					<Chat
						asked={chat}
						client={client}
						name={t("chatAboutDiscussion", number)}
						onBack={focus}
						onClose={() => {
							setChat(undefined);
							focus();
						}}
					/>
				)}
			</div>
			<footer className={look.foot}>
				{HINTS.map(([keys, command]) => (
					<span key={keys}>
						<kbd>{keys}</kbd> {KEYS[command].about.replace(/[,:].*/, "")}
					</span>
				))}
				{copied ? <output className={look.typed}>{t("copied")}</output> : null}
			</footer>
			{help ? (
				<KeyPage
					groups={{ move: t("groupMove"), write: t("groupWrite"), view: t("groupDiscussion") }}
					keys={KEYS}
					onClose={() => setHelp(false)}
				/>
			) : null}
		</div>
	);
}

const HINTS = [
	["j k", "down"],
	["]n", "nextNew"],
	["⏎", "enter"],
	["r", "reply"],
	["c", "comment"],
	["a", "suggest"],
	["S", "send"],
	["?", "keys"],
] as const satisfies readonly (readonly [string, Command])[];

const isLink = (url: string) => /^https?:\/\//.test(url);

/** What is selected in the page, as a quote to answer. */
function quotedIn(page: Element | null): string {
	const selection = window.getSelection();
	const text = selection?.toString().trim() ?? "";
	if (text === "" || page?.contains(selection!.anchorNode) !== true) return "";
	return `${text
		.split("\n")
		.map((line) => `> ${line}`.trimEnd())
		.join("\n")}\n\n`;
}

function ThreadEnd({ thread, drafts }: { thread: DiscussionThread; drafts: readonly DiscussionDraft[] }) {
	const { t } = useMessages(messages);
	const mine = drafts.filter((draft) => draft.thread === thread.id);
	return (
		<span className={css.end}>
			{thread.answer === true ? <span className={css.answer}>✓</span> : null}
			{mine.some(({ suggested }) => suggested === true) ? <span className={look.agent}>◆</span> : null}
			{mine.some(({ suggested }) => suggested !== true) ? "✎" : null}
			{thread.unread > 0 ? (
				<span className={look.problem}>{t("unread", thread.unread)}</span>
			) : (
				<span className={look.size}>{thread.comments.length}</span>
			)}
		</span>
	);
}

type CommentProps = {
	readonly comment: DiscussionComment;
	readonly viewer: string;
	readonly isAnswer: boolean;
	readonly now: boolean;
	readonly onReply: (() => void) | undefined;
};

function Comment({ comment, viewer, isAnswer, now, onReply }: CommentProps) {
	const { t } = useMessages(messages);
	const shown = useRef<HTMLElement>(null);
	useEffect(() => {
		if (now) shown.current?.scrollIntoView?.({ block: "nearest" });
	}, [now]);
	const gone = comment.deleted === true ? t("commentDeleted") : undefined;
	return (
		<article
			aria-current={now ? "true" : undefined}
			className={`${look.comment} ${css.comment}`}
			data-answer={isAnswer ? "" : undefined}
			ref={shown}
		>
			<header>
				<strong>{comment.author === viewer ? t("you") : comment.author}</strong>{" "}
				<TimeAgo at={Date.parse(comment.at) as EpochMs} />
				{comment.edited === true ? ` · ${t("edited")}` : ""}
				{isAnswer ? <span className={css.answer}> · ✓ {t("theAnswer")}</span> : null}{" "}
				{isLink(comment.url) ? (
					<a href={comment.url} rel="noopener noreferrer" target="_blank">
						{t("onGitHub")}
					</a>
				) : null}
				{onReply === undefined || gone !== undefined ? null : (
					<button className={css.reply} onClick={onReply} type="button">
						{t("reply")}
					</button>
				)}
			</header>
			{gone !== undefined ? (
				<p className={look.size}>{gone}</p>
			) : comment.hidden === true ? (
				<details>
					<summary>{t("commentHidden")}</summary>
					<Markdown text={comment.body} />
				</details>
			) : (
				<Markdown text={comment.body} />
			)}
		</article>
	);
}

type MineProps = {
	readonly draft: DiscussionDraft;
	readonly busy: boolean;
	readonly onEdit: () => void;
	readonly onKeep: () => void;
	readonly onDrop: () => void;
};

/** What the person, or the agent for them, wrote and didn't send. */
function Mine({ draft, busy, onEdit, onKeep, onDrop }: MineProps) {
	const { t } = useMessages(messages);
	const isAgents = draft.suggested === true;
	return (
		<article className={`${look.comment} ${isAgents ? look.private : css.draft}`}>
			<header>
				<strong>
					{isAgents ? <span className={look.agent}>◆ </span> : null}
					{t(isAgents ? "agentsAnswer" : draft.thread === undefined ? "yourComment" : "yourReply")}
				</strong>{" "}
				{t(isAgents ? "onlyYouSee" : "notSent")}
			</header>
			<Markdown text={draft.body} />
			<div className={look.buttons}>
				{isAgents ? (
					<button disabled={busy} onClick={onKeep} type="button">
						{t("keepAnswer")}
					</button>
				) : null}
				<button onClick={onEdit} type="button">
					{t("edit")} <kbd>e</kbd>
				</button>
				<button disabled={busy} onClick={onDrop} type="button">
					{t("drop")} <kbd>d</kbd>
				</button>
			</div>
		</article>
	);
}

type BoxProps = {
	readonly client: DiscussionClient;
	readonly writing: Writing;
	readonly locked: boolean;
	readonly onClose: () => void;
};

function Box({ client, writing, locked, onClose }: BoxProps) {
	const { t } = useMessages(messages);
	const key = keyOf(writing);
	const [body, setBody] = useState(() => {
		const before = client.typed.get(key) ?? "";
		const isEdit = writing.draft !== undefined;
		return before === "" || isEdit ? before || writing.start : `${before}${writing.start}`;
	});
	const { busy, error, run } = useAsked();
	const isEmpty = body.trim() === "";
	const finish = async (method: "draft" | "post") => {
		if (isEmpty) return;
		const { draft, thread } = writing;
		const written = { body, ...(draft === undefined ? { thread } : { id: draft }) };
		if (!(await run(() => client.ask(method, written)))) return;
		client.typed.delete(key);
		onClose();
	};
	return (
		<div className={look.composer}>
			<TextBox
				focus
				label={t(writing.thread === undefined ? "yourComment" : "yourReply")}
				onClose={onClose}
				onKey={(name) => {
					if (name === "ctrl+s") void finish("draft");
					else if (name === "ctrl+y") void finish("post");
					else return false;
					return true;
				}}
				onText={(text) => {
					setBody(text);
					client.typed.set(key, text);
				}}
				started={writing.draft === undefined}
				text={body}
			/>
			<div className={look.buttons}>
				<button data-main="" disabled={busy || isEmpty} onClick={() => void finish("draft")} type="button">
					{t("keepDraft")} <kbd>ctrl+s</kbd>
				</button>
				<button disabled={busy || isEmpty || locked} onClick={() => void finish("post")} type="button">
					{t("postNow")} <kbd>ctrl+y</kbd>
				</button>
			</div>
			{error === undefined ? null : (
				<p className={look.problem} role="alert">
					{error}
				</p>
			)}
		</div>
	);
}
