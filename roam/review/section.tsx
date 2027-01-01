import type { EpochMs } from "@earendil-works/pi-roam/v1";
import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { TimeAgo } from "@earendil-works/pi-roam/v1/web/sessions";
import {
	type ReactNode,
	type Ref,
	useEffect,
	useImperativeHandle,
	useRef,
	useState,
	useSyncExternalStore,
} from "react";
import type { Ai, Commits, Draft, Finding, Outline, Thread, Verdict } from "../trail/review-messages.ts";
import { Suggested, TalkPrivately, useAsking } from "./agent.tsx";
import type { ReviewClient } from "./client.ts";
import type { Command } from "./keys.ts";
import { messages } from "./messages.ts";
import { fileName, type Spot } from "./model.ts";
import css from "./review.module.css";
import { Composer, Resolve, Talk, useAsked } from "./talk.tsx";
import { TextBox, type TextBoxHandle } from "./text-box.tsx";
import {
	askedAt,
	atLine,
	draftGroups,
	excerpt,
	FILTERS,
	type Filter,
	type Lines,
	type Listed,
	lastOf,
	placeName,
	threadGroups,
	toSend,
} from "./writing.ts";

export type SectionHandle = {
	/** Does what a command means in the section, or says that it means nothing there. */
	readonly run: (command: Command) => boolean;
};
export type SectionProps = {
	readonly client: ReviewClient;
	readonly outline: Outline;
	/** Gives the keys back to the review. */
	readonly onKeys: () => void;
	/** Shows a line in the code. */
	readonly onShow: (spot: Spot) => void;
	/** Opens the chat with the agent. */
	readonly onChat: () => void;
	/** Opens what the agent found as a comment to edit. */
	readonly onEdit: (finding: Finding) => void;
	/** Goes to the code to choose lines for something new. */
	readonly onNew: () => void;
	/** Shows some of the commits, or all of them. */
	readonly onCommits: (run?: Commits["run"]) => void;
	readonly ref: Ref<SectionHandle>;
};

/** A comment on more lines shows the last of them. */
const MAX_LINES = 8;

type Named = { readonly id: string };

/** The item that is picked in a list, which stays near its place when its items come and go. */
export function usePicked<T extends Named>(groups: readonly Listed<T>[]) {
	const items = groups.flatMap((group) => group.items);
	const [kept, setKept] = useState({ id: "", at: 0 });
	const found = items.findIndex(({ id }) => id === kept.id);
	const at = found >= 0 ? found : Math.min(kept.at, items.length - 1);
	const pick = (to: number) => {
		const next = Math.min(Math.max(to, 0), items.length - 1);
		if (next >= 0) setKept({ id: items[next]!.id, at: next });
	};
	const move = (command: Command): boolean => {
		const to = { down: at + 1, up: at - 1, top: 0, bottom: items.length - 1 }[command as string];
		if (to !== undefined) pick(to);
		return to !== undefined;
	};
	return { picked: items[at], pick: (id: string) => pick(items.findIndex((one) => one.id === id)), move };
}

type ListProps<T> = {
	readonly title: string;
	readonly groups: readonly Listed<T>[];
	readonly picked: string | undefined;
	readonly onPick: (id: string) => void;
	/** What is marked besides the one that is picked. */
	readonly marked?: ReadonlySet<string>;
	readonly onNew?: () => void;
	readonly newLabel?: string;
	readonly extra?: ReactNode;
	readonly none: string;
	readonly row: (item: T) => { readonly name: string; readonly end: ReactNode; readonly text: string };
};

export function List<T extends Named>({
	title,
	groups,
	picked,
	onPick,
	marked,
	onNew,
	newLabel,
	extra,
	none,
	row,
}: ListProps<T>) {
	const { t } = useMessages(messages);
	const list = useRef<HTMLElement>(null);
	useEffect(() => {
		void picked;
		list.current?.querySelector("[aria-current]")?.scrollIntoView?.({ block: "nearest" });
	}, [picked]);
	return (
		<nav aria-label={title} className={css.list} ref={list}>
			<header>
				<strong>{title}</strong>
				{extra}
				{onNew === undefined ? null : (
					<button onClick={onNew} type="button">
						{newLabel}
					</button>
				)}
			</header>
			{groups.length === 0 ? <p className={css.quiet}>{none}</p> : null}
			{groups.map(({ group, items }) => (
				<section key={group}>
					<h3 className={css.heading}>
						{t(group as "toSend")} <span className={css.size}>{items.length}</span>
					</h3>
					{items.map((item) => {
						const { name, end, text } = row(item);
						return (
							<button
								aria-current={item.id === picked ? "true" : undefined}
								className={css.entry}
								data-marked={marked?.has(item.id) === true ? "" : undefined}
								key={item.id}
								onClick={() => onPick(item.id)}
								type="button"
							>
								<span>
									<span className={css.name}>{name}</span>
									{end}
								</span>
								<span className={css.first}>{text}</span>
							</button>
						);
					})}
				</section>
			))}
		</nav>
	);
}

export const firstWords = (body: string): string => /\S.*/.exec(body)?.[0].trim() ?? "";

type OnProps = {
	readonly client: ReviewClient;
	readonly outline: Outline;
	readonly lines: Partial<Lines> & { readonly path: string };
	readonly about?: ReactNode;
	readonly onShow: (spot: Spot) => void;
	readonly children: ReactNode;
};

/** What a thread or a comment is on: its place, a few lines of its code, and what can be done with it. */
export function On({ client, outline, lines, about, onShow, children }: OnProps) {
	const { t } = useMessages(messages);
	const { path, side = "head", line, endLine } = lines;
	const spot = atLine(outline, lines);
	useEffect(() => {
		if (outline.files.some((file) => file.path === path)) client.want(path);
	}, [client, outline, path]);
	const { files } = useSyncExternalStore(client.subscribe, client.known);
	const last = line === undefined ? 0 : Math.max(line, endLine ?? line);
	const around =
		line === undefined
			? []
			: excerpt(files[path]?.lines ?? [], { side, line: Math.max(line, last - MAX_LINES), endLine: last }, 1);
	return (
		<>
			<header className={css.on}>
				<strong>{placeName(outline, lines)}</strong>
				<span>{fileName(path)}</span>
				{about}
				<span className={css.busy} />
				{spot === undefined ? null : (
					<button onClick={() => onShow(spot)} type="button">
						{t("showInCode")} <kbd>⏎</kbd>
					</button>
				)}
				{children}
			</header>
			{around.length === 0 ? null : (
				<div className={css.excerpt}>
					{around.map(({ line: one, on }) => (
						<div className={css.line} data-kind={one.k} data-on={on ? "" : undefined} key={`${one.o} ${one.n}`}>
							<span className={css.number}>{side === "base" ? one.o : one.n}</span>
							<span className={css.sign}>{one.k === "add" ? "+" : one.k === "del" ? "-" : ""}</span>
							<span>{one.t}</span>
						</div>
					))}
				</div>
			)}
		</>
	);
}

/** The pull request's threads: who waits for whom, and the conversation that is picked. */
export function ThreadsSection({ client, outline, onKeys, onShow, onNew, onChat, ref }: SectionProps) {
	const { t } = useMessages(messages);
	const { threads } = useSyncExternalStore(client.subscribe, client.known);
	const [filter, setFilter] = useState<Filter>("all");
	const groups = threadGroups(threads, filter);
	const { picked, pick, move } = usePicked<Thread>(groups);
	const nextFilter = () => setFilter(FILTERS[(FILTERS.indexOf(filter) + 1) % FILTERS.length]!);
	const reply = useRef<TextBoxHandle>(null);
	const { run } = useAsked();
	useImperativeHandle(ref, () => ({
		run: (command) => {
			if (move(command)) return true;
			if (command === "open" && picked !== undefined) {
				const spot = atLine(outline, picked);
				if (spot !== undefined) onShow(spot);
			} else if (command === "reply") reply.current?.focus();
			else if (command === "filter") nextFilter();
			else if (command === "resolve" && picked !== undefined)
				void run(() => client.ask("resolve", { thread: picked.id, resolved: picked.resolved !== true }));
			else return false;
			return true;
		},
	}));
	return (
		<div className={css.section}>
			<List
				extra={
					<button onClick={nextFilter} type="button">
						{t(`only_${filter}`)} <kbd>f</kbd>
					</button>
				}
				groups={groups}
				newLabel={t("newThreadButton")}
				none={t("noThreads")}
				onNew={onNew}
				onPick={pick}
				picked={picked?.id}
				row={(thread) => {
					const last = thread.comments.at(-1);
					return {
						name: placeName(outline, thread),
						end: (
							<span className={css.size}>
								{thread.outdated === true ? `${t("outdated")} ` : ""}
								{last === undefined ? null : <TimeAgo at={Date.parse(last.at) as EpochMs} />}
							</span>
						),
						text:
							last === undefined
								? ""
								: `${last.author === threads?.viewer ? t("you") : last.author}: ${firstWords(last.body)}`,
					};
				}}
				title={t("threads")}
			/>
			{picked === undefined ? null : (
				<div className={css.detail}>
					<On
						about={picked.outdated === true ? <span>{t("outdatedAbout")}</span> : null}
						client={client}
						lines={picked}
						onShow={onShow}
						outline={outline}
					>
						<Resolve client={client} thread={picked} />
					</On>
					<Talk
						client={client}
						focus={false}
						key={picked.id}
						onChat={onChat}
						onReplying={onKeys}
						ref={reply}
						replying
						thread={picked}
					/>
				</div>
			)}
		</div>
	);
}

const suggestedGroup = (ai: Ai | undefined): readonly Listed<Finding>[] => {
	const items = ai?.findings.filter(({ state }) => state === undefined) ?? [];
	return items.length === 0 ? [] : [{ group: "suggestedByAgent", items }];
};

/** The person's comments that are not sent yet, and the review they go out with. */
export function CommentsSection({ client, outline, onKeys, onShow, onNew, onChat, onEdit, ref }: SectionProps) {
	const { t } = useMessages(messages);
	const { drafts, threads, about, ai } = useSyncExternalStore(client.subscribe, client.known);
	const groups: readonly Listed<Draft | Finding>[] = [...draftGroups(drafts), ...suggestedGroup(ai)];
	const { picked: item, pick, move } = usePicked(groups);
	const finding = item !== undefined && "text" in item ? item : undefined;
	const picked = item !== undefined && "body" in item ? item : undefined;
	const box = useRef<TextBoxHandle>(null);
	const { error, run } = useAsked();
	const onGitHub = about?.pull !== undefined;
	const drop = (draft: Draft) => void run(() => client.ask("undraft", { ids: [draft.id] }));
	const linesOf = ({ thread, ...draft }: Draft) =>
		threads?.threads.find(({ id }) => id === thread) ?? (draft satisfies Lines);
	useImperativeHandle(ref, () => ({
		run: (command) => {
			if (move(command)) return true;
			if (finding !== undefined && command === "edit") onEdit(finding);
			else if (finding !== undefined && command === "drop")
				void run(() => client.ask("finding", { id: finding.id, state: "dismissed" }));
			else if (item === undefined) return false;
			else if (command === "open") {
				const spot = atLine(outline, "text" in item ? item : linesOf(item));
				if (spot !== undefined) onShow(spot);
			} else if (command === "edit") box.current?.focus();
			else if (command === "drop" && picked !== undefined) drop(picked);
			else return false;
			return true;
		},
	}));
	return (
		<div className={css.section}>
			<List
				groups={groups}
				newLabel={t("newButton")}
				none={t("noComments")}
				onNew={onNew}
				onPick={pick}
				picked={item?.id}
				row={(one) =>
					"text" in one
						? {
								name: placeName(outline, one),
								end: <span className={css.agent}>{t("new")}</span>,
								text: firstWords(one.text),
							}
						: {
								name: placeName(outline, linesOf(one)),
								end: (
									<span className={css.size} data-kind={one.kind}>
										{t(one.thread === undefined ? one.kind : "aReply")}
									</span>
								),
								text: firstWords(one.body),
							}
				}
				title={t("comments")}
			/>
			<div className={css.detail}>
				{finding === undefined ? null : (
					<>
						<On client={client} lines={finding} onShow={onShow} outline={outline}>
							{null}
						</On>
						<Suggested client={client} finding={finding} key={finding.id} onEdit={onEdit} />
					</>
				)}
				{picked === undefined ? null : (
					<>
						<On
							about={
								<span>
									{picked.thread === undefined ? `${t(picked.kind)}, ` : ""}
									{t(picked.leftOut === true ? "leftOutOf" : "notSent")}
									{picked.adrift === true ? `, ${t("adrift")}` : ""}
								</span>
							}
							client={client}
							lines={linesOf(picked)}
							onShow={onShow}
							outline={outline}
						>
							<button
								onClick={() =>
									void run(() =>
										client.ask("draft", {
											id: picked.id,
											kind: picked.kind,
											body: picked.body,
											leftOut: picked.leftOut !== true,
										}),
									)
								}
								type="button"
							>
								{t(picked.leftOut === true ? "putBack" : "leaveOut")}
							</button>
							<button onClick={() => drop(picked)} type="button">
								{t("drop")} <kbd>cd</kbd>
							</button>
						</On>
						<Composer
							client={client}
							key={`${picked.id} ${picked.body} ${picked.kind}`}
							onClose={onKeys}
							onDone={onKeys}
							onGitHub={onGitHub}
							ref={box}
							writing={{ what: "edit", draft: picked }}
						/>
						{ai?.blocked === undefined && picked.thread === undefined ? (
							<TalkPrivately
								asked={askedAt(ai, picked.path, picked.side, lastOf(picked))}
								client={client}
								key={picked.id}
								onChat={onChat}
								subject={{ draft: picked.id }}
								use={{ label: t("useWording"), take: (text) => box.current?.addLines(text, 0) }}
							/>
						) : null}
					</>
				)}
				{error === undefined ? null : <p className={css.problem}>{error}</p>}
				{onGitHub ? <Send client={client} onKeys={onKeys} /> : <CopyAll client={client} onChat={onChat} />}
			</div>
		</div>
	);
}

const SUMMARY = "summary";

/** The end of the comments: the whole review goes to GitHub from here, and only from here. */
function Send({ client, onKeys }: Pick<SectionProps, "client" | "onKeys">) {
	const { t } = useMessages(messages);
	const { drafts } = useSyncExternalStore(client.subscribe, client.known);
	const [body, setBody] = useState(client.typed.get(SUMMARY) ?? drafts?.body ?? "");
	const [sent, setSent] = useState<string>();
	const { busy, error, run } = useAsked();
	const going = toSend(drafts);
	const isBusy = busy || drafts?.sending === true;
	const verdictOf = (verdict?: Verdict) => verdict ?? drafts?.verdict ?? "comment";
	const keep = () => client.ask("summary", { verdict: verdictOf(), body });
	const send = (verdict: Verdict) =>
		void run(async () => {
			await client.ask("summary", { verdict: verdictOf(verdict), body });
			const { url } = await client.ask("send", {});
			client.typed.delete(SUMMARY);
			setBody("");
			setSent(url);
		});
	const isBlocking = going.some(({ kind, thread }) => kind === "blocking" && thread === undefined);
	const button = (verdict: Verdict, disabled = false) => (
		<button
			data-main={verdict === (isBlocking ? "request-changes" : "comment") ? "" : undefined}
			disabled={isBusy || disabled}
			onClick={() => send(verdict)}
			type="button"
		>
			{t(verdict)}
		</button>
	);
	return (
		<section aria-label={t("sendReview", going.length)} className={css.send}>
			{sent === undefined ? null : (
				<output>
					{t("sent")}{" "}
					{/^https?:\/\//.test(sent) ? (
						<a href={sent} rel="noopener noreferrer" target="_blank">
							{t("seeOnGitHub")}
						</a>
					) : null}
				</output>
			)}
			<span>{t(isBusy ? "sending" : "sendAs", going.length)}</span>
			<div>
				<TextBox
					key={sent}
					label={t("summary")}
					onClose={() => {
						void keep().catch(() => {});
						onKeys();
					}}
					onText={(text) => {
						setBody(text);
						client.typed.set(SUMMARY, text);
					}}
					placeholder={t("summaryEmpty")}
					text={body}
				/>
				{button("request-changes")}
				{button("comment", going.length === 0 && body.trim() === "")}
				{button("approve")}
				{button("draft", going.length === 0 && body.trim() === "")}
			</div>
			{error === undefined ? null : (
				<p className={css.problem} role="alert">
					{error}
				</p>
			)}
		</section>
	);
}

/** A folder's review goes nowhere by itself: the person takes it along. */
function CopyAll({ client, onChat }: Pick<SectionProps, "client" | "onChat">) {
	const { t } = useMessages(messages);
	const { busy, error, run } = useAsked();
	const [copied, setCopied] = useState(false);
	const { ask, busy: isAsking, notice } = useAsking(client);
	const { ai, drafts } = useSyncExternalStore(client.subscribe, client.known);
	const copy = () =>
		void run(async () => {
			const { text } = await client.ask("markdown", {});
			await navigator.clipboard.writeText(text);
			setCopied(true);
		});
	return (
		<section className={css.send}>
			<div>
				{ai === undefined || ai.blocked !== undefined ? null : (
					<button
						data-main=""
						disabled={isAsking || toSend(drafts).length === 0}
						onClick={() => ask({ kind: "comments" }, onChat)}
						type="button"
					>
						{t("giveToAgent")}
					</button>
				)}
				<button disabled={busy} onClick={copy} type="button">
					{t("copyAll")}
				</button>
				{copied ? <output>{t("copied")}</output> : null}
			</div>
			{notice}
			{error === undefined ? null : <p className={css.problem}>{error}</p>}
		</section>
	);
}
