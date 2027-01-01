import { Markdown } from "@earendil-works/elanor-markdown/react";
import type { EpochMs } from "@earendil-works/pi-roam/v1";
import { type Held, useAction, useHeld, useLinks, useMessages } from "@earendil-works/pi-roam/v1/web";
import { TimeAgo } from "@earendil-works/pi-roam/v1/web/sessions";
import { type KeyboardEvent, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { MyReviews, type Ongoing } from "../review/contract.ts";
import { KeyPage } from "../review/key-page.tsx";
import look from "../review/review.module.css";
import { DiscussionPage } from "./discussion.tsx";
import css from "./list.module.css";
import { ListClient } from "./list-client.ts";
import { type Command, KEYS, press } from "./list-keys.ts";
import type { ListHost, ListPull } from "./list-messages.ts";
import { keyOf, numberOf, type Place, placesOf, type Scope, SECTIONS, shownIn, type View } from "./list-model.ts";
import { messages } from "./messages.ts";
import type { MyTrail } from "./own.ts";
import { Repositories } from "./repositories.tsx";
import { tabId } from "./tab.ts";

const REVIEWS = ["reviews"] as const;
const PAGE = 10;
const NO_PULLS: readonly ListPull[] = [];
const NO_HOSTS: readonly ListHost[] = [];

/** The list of pull requests as trail tells it, for as long as a part of a page shows it. */
export function useListClient(mine: Held<typeof MyTrail>, name: string): ListClient {
	const action = useAction(mine);
	const [client] = useState(
		() =>
			new ListClient(
				(ctx) => mine.plain.review({ tab: `${tabId()}-${name}`, target: { list: true } }, ctx),
				action.overlap,
			),
	);
	useEffect(() => {
		client.start();
		return () => client.stop();
	}, [client]);
	return client;
}

type ListPageProps = {
	readonly mine: Held<typeof MyTrail>;
	readonly onAgain: () => void;
};

/** The pull requests a person follows, and from there the repositories they come from. */
export function ListPage({ mine, onAgain }: ListPageProps) {
	const { t } = useMessages(messages);
	const client = useListClient(mine, "list");
	const { link, error } = useSyncExternalStore(client.subscribe, client.known);
	const [repositories, setRepositories] = useState(false);
	const [discussion, setDiscussion] = useState<ListPull>();
	const [at, setAt] = useState<At>({ view: { filter: "" }, cursor: { key: "", at: 0 } });
	if (link === "moved" || link === "ended") {
		return (
			<div className={`${look.look} ${look.review}`}>
				<div className={look.wait} role="alert">
					{link === "moved" ? t("listMoved") : (error ?? t("ended"))}
					<button onClick={onAgain} type="button">
						{t(link === "moved" ? "useListHere" : "openAgain")}
					</button>
				</div>
			</div>
		);
	}
	if (discussion !== undefined)
		return (
			<DiscussionPage key={keyOf(discussion)} mine={mine} of={discussion} onBack={() => setDiscussion(undefined)} />
		);
	return repositories ? (
		<Repositories client={client} mine={mine} onBack={() => setRepositories(false)} />
	) : (
		<PullList
			at={at}
			client={client}
			onAt={setAt}
			onDiscussion={setDiscussion}
			onRepositories={() => setRepositories(true)}
		/>
	);
}

/** Where a person is in the list, which they come back to. */
type At = { readonly view: View; readonly cursor: { readonly key: string; readonly at: number } };
type PullListProps = {
	readonly client: ListClient;
	readonly at: At;
	readonly onAt: (at: At) => void;
	readonly onDiscussion: (one: ListPull) => void;
	readonly onRepositories: () => void;
};

function PullList({ client, at: { view, cursor }, onAt, onDiscussion, onRepositories }: PullListProps) {
	const { t } = useMessages(messages);
	const { list, hosts = NO_HOSTS } = useSyncExternalStore(client.subscribe, client.known);
	const pulls = list?.pulls ?? NO_PULLS;
	const reviews = useHeld(MyReviews, {}, REVIEWS);
	const held = reviews.kind === "ready" ? reviews.held : undefined;
	const starting = useAction(held);
	const links = useLinks();
	const [every, setEvery] = useState(false);
	const [folded, setFolded] = useState<ReadonlySet<string>>(new Set());
	const [typed, setTyped] = useState("");
	const [help, setHelp] = useState(false);
	const [failed, setFailed] = useState<string>();
	const root = useRef<HTMLDivElement>(null);
	const filter = useRef<HTMLInputElement>(null);
	useEffect(() => root.current?.focus({ preventScroll: true }), []);

	const shown = useMemo(() => shownIn(pulls, view), [pulls, view]);
	const { places, quiet } = useMemo(
		() => placesOf(hosts, pulls, view, { every, folded }),
		[hosts, pulls, view, every, folded],
	);
	const found = shown.findIndex((pull) => keyOf(pull) === cursor.key);
	// What was under the cursor may have left the list: the one that took its place is next.
	const at = found >= 0 ? found : Math.min(cursor.at, Math.max(shown.length - 1, 0));
	const pull = shown[at];
	const goTo = (to: number) => {
		const next = Math.min(Math.max(to, 0), shown.length - 1);
		if (shown[next] !== undefined) onAt({ view, cursor: { key: keyOf(shown[next]), at: next } });
	};
	const show = (change: Partial<View>) => onAt({ view: { ...view, ...change }, cursor: { key: "", at: 0 } });
	const progress = useMemo(
		() =>
			new Map(
				(held?.data.reviews ?? []).flatMap((review) =>
					review.target.pull === undefined
						? []
						: [[`${review.target.pull.host}/${review.target.pull.repo}#${review.target.pull.number}`, review]],
				),
			),
		[held?.data.reviews],
	);

	const change = (method: "done" | "mute" | "size", { host, repo, number }: ListPull, params: object = {}) => {
		setFailed(undefined);
		client.ask(method, { host, repo, number, ...params }).catch((error: Error) => setFailed(error.message));
	};
	const open = (one: ListPull) => {
		const { host, repo, number, title, discussion } = one;
		if (discussion === true) return onDiscussion(one);
		if (held === undefined) return;
		void starting.run(async (ctx) => {
			const place = await held.plain.open(
				{ target: { pull: { host, repo, number } }, name: `#${number} ${title}`.slice(0, NAME_LENGTH) },
				ctx,
			);
			links.open({ kind: "thing", ...place });
		});
	};
	const sectionBy = (by: number) => {
		const all = [undefined, ...SECTIONS];
		show({ section: all[(all.indexOf(view.section) + by + all.length) % all.length] });
	};
	const placeBy = (by: number) => {
		const all: readonly Scope[] = [{}, ...places];
		const now = all.findIndex(({ host, repo }) => host === view.host && repo === view.repo);
		const { host, repo } = all[(now + by + all.length) % all.length]!;
		show({ host, repo });
	};
	const fold = (host: string) => {
		const next = new Set(folded);
		if (!next.delete(host)) next.add(host);
		setFolded(next);
	};
	const run = (command: Command) => {
		if (help) {
			setHelp(false);
			if (command === "escape" || command === "keys") return;
		}
		switch (command) {
			case "keys":
				return setHelp(true);
			case "down":
				return goTo(at + 1);
			case "up":
				return goTo(at - 1);
			case "top":
				return goTo(0);
			case "bottom":
				return goTo(shown.length - 1);
			case "halfDown":
				return goTo(at + PAGE);
			case "halfUp":
				return goTo(at - PAGE);
			case "all":
				return show({ section: undefined });
			case "finished":
				return show({ section: "done" });
			case "waiting":
			case "requested":
			case "yours":
			case "watching":
				return show({ section: command });
			case "nextSection":
				return sectionBy(1);
			case "previousSection":
				return sectionBy(-1);
			case "nextRepo":
				return placeBy(1);
			case "previousRepo":
				return placeBy(-1);
			case "everyRepo":
				return setEvery(!every);
			case "fold": {
				const host = view.host ?? pull?.host;
				return host === undefined ? undefined : fold(host);
			}
			case "filter":
				return filter.current?.focus();
			case "repositories":
				return onRepositories();
			case "escape":
				return view.filter !== "" ? show({ filter: "" }) : show({ host: undefined, repo: undefined });
		}
		if (pull === undefined) return;
		switch (command) {
			case "open":
				return open(pull);
			case "done":
				return change("done", pull, { done: pull.section !== "done" });
			case "mute":
				return change("mute", pull, { muted: pull.muted !== true });
			case "size":
				return change("size", pull);
			case "github":
				return onGitHub(pull);
		}
	};
	const keydown = (event: KeyboardEvent) => {
		if (event.nativeEvent.isComposing || (event.target as Element).closest("input, textarea") !== null) return;
		if (event.key === "Enter" && (event.target as Element).closest("button, a") !== null) return;
		const pressed = press(typed, event.nativeEvent);
		if (pressed === undefined) return;
		event.preventDefault();
		setTyped(pressed.typed);
		if ("command" in pressed) run(pressed.command);
	};

	const checked = hosts.flatMap(({ polled }) => (polled === undefined ? [] : [Date.parse(polled)]));
	const problem = starting.error ?? failed ?? list?.problem;
	return (
		// biome-ignore lint/a11y/noStaticElementInteractions: the keys are for everything in the list.
		<div
			className={`${look.look} ${look.review}`}
			onKeyDown={keydown}
			ref={root}
			// biome-ignore lint/a11y/noNoninteractiveTabindex: it takes the keys.
			tabIndex={0}
		>
			<header className={look.head}>
				<strong>{t("pulls")}</strong>
				<span className={look.busy}>
					{checked.length === 0 ? t("notChecked") : <CheckedAt at={Math.max(...checked) as EpochMs} />}
				</span>
				<input
					aria-label={t("filter")}
					className={css.filter}
					onChange={(event) => show({ filter: event.target.value })}
					onKeyDown={(event) => {
						if (event.key !== "Enter" && event.key !== "Escape") return;
						event.preventDefault();
						if (event.key === "Escape") show({ filter: "" });
						root.current?.focus({ preventScroll: true });
					}}
					placeholder={`/ ${t("filterHint")}`}
					ref={filter}
					type="text"
					value={view.filter}
				/>
				<button onClick={onRepositories} type="button">
					{t("repositories")}
				</button>
			</header>
			{problem === undefined ? null : (
				<p className={css.problem} role="alert">
					{problem}
				</p>
			)}
			{hosts.map(({ name, error }) =>
				error === undefined ? null : (
					<p className={css.problem} key={name} role="alert">
						{t("hostFailed", name, error)}
					</p>
				),
			)}
			<div className={look.body}>
				<nav aria-label={t("show")} className={css.side}>
					<h2>{t("show")}</h2>
					{[undefined, ...SECTIONS].map((section) => (
						<SideRow
							count={shownIn(pulls, { ...view, section }).length}
							key={section ?? "all"}
							name={t(section === undefined ? "showAll" : `section_${section}`)}
							now={view.section === section}
							onPick={() => show({ section })}
						/>
					))}
					<h2>{t("repositories")}</h2>
					<SideRow
						name={t("allRepositories")}
						now={view.host === undefined}
						onPick={() => show({ host: undefined, repo: undefined })}
					/>
					{places.map((place) => (
						<PlaceRow
							folded={folded.has(place.host!)}
							key={`${place.host}/${place.repo ?? ""}`}
							now={view.host === place.host && view.repo === place.repo}
							onFold={() => fold(place.host!)}
							onPick={() => show({ host: place.host, repo: place.repo })}
							place={place}
						/>
					))}
					{quiet === 0 ? null : (
						<button className={css.quiet} onClick={() => setEvery(true)} type="button">
							{t("quietRepositories", quiet)}
						</button>
					)}
				</nav>
				<main className={css.main}>
					<Pulls
						at={at}
						isEmpty={hosts.every(({ repos }) => repos.length === 0)}
						onOpen={open}
						onPick={goTo}
						onRepositories={onRepositories}
						progress={progress}
						pulls={list === undefined ? undefined : shown}
						grouped={view.section === undefined}
					/>
					{pull === undefined ? null : (
						<Details
							key={keyOf(pull)}
							onRun={run}
							pending={starting.pending}
							pull={pull}
							review={progress.get(keyOf(pull))}
						/>
					)}
				</main>
			</div>
			<footer className={look.foot}>
				{HINTS.map(([keys, command]) => (
					<span key={keys}>
						<kbd>{keys}</kbd> {KEYS[command].about.replace(/[,:].*/, "")}
					</span>
				))}
			</footer>
			{help ? (
				<KeyPage
					groups={{ move: t("groupMove"), pull: t("groupPull"), view: t("groupView") }}
					keys={KEYS}
					onClose={() => setHelp(false)}
				/>
			) : null}
		</div>
	);
}

const NAME_LENGTH = 200;
const HINTS = [
	["enter", "open"],
	["d", "done"],
	["m", "mute"],
	["s", "size"],
	["[ ]", "nextSection"],
	["J K", "nextRepo"],
	["?", "keys"],
] as const satisfies readonly (readonly [string, Command])[];

const onGitHub = ({ url }: ListPull) => {
	if (/^https?:\/\//.test(url)) window.open(url, "_blank", "noopener,noreferrer");
};

function CheckedAt({ at }: { readonly at: EpochMs }) {
	const { t } = useMessages(messages);
	return (
		<>
			{t("checked")} <TimeAgo at={at} />
		</>
	);
}

type SideRowProps = {
	readonly name: string;
	readonly count?: number;
	readonly now: boolean;
	readonly onPick: () => void;
};

const SideRow = ({ name, count, now, onPick }: SideRowProps) => (
	<button aria-current={now ? "true" : undefined} className={css.row} onClick={onPick} type="button">
		<span>{name}</span>
		<span className={css.count}>{count === 0 ? "" : count}</span>
	</button>
);

type PlaceRowProps = {
	readonly place: Place;
	readonly now: boolean;
	readonly folded: boolean;
	readonly onPick: () => void;
	readonly onFold: () => void;
};

function PlaceRow({ place: { name, repo, count, error }, now, folded, onPick, onFold }: PlaceRowProps) {
	if (repo !== undefined) {
		return (
			<div className={css.repo}>
				<SideRow count={count} name={name} now={now} onPick={onPick} />
			</div>
		);
	}
	return (
		<div className={css.host}>
			<button aria-expanded={!folded} aria-label={name} onClick={onFold} type="button">
				{folded ? "▸" : "▾"}
			</button>
			<span data-failed={error === undefined ? undefined : ""}>●</span>
			<SideRow count={count} name={name} now={now} onPick={onPick} />
		</div>
	);
}

type PullsProps = {
	/** Missing until trail read them. */
	readonly pulls: readonly ListPull[] | undefined;
	readonly at: number;
	readonly grouped: boolean;
	/** They follow no repository. */
	readonly isEmpty: boolean;
	readonly progress: ReadonlyMap<string, Ongoing>;
	readonly onPick: (at: number) => void;
	readonly onOpen: (pull: ListPull) => void;
	readonly onRepositories: () => void;
};

function Pulls({ pulls, at, grouped, isEmpty, progress, onPick, onOpen, onRepositories }: PullsProps) {
	const { t } = useMessages(messages);
	const now = useRef<HTMLDivElement>(null);
	const here = pulls?.[at];
	const key = here && keyOf(here);
	useEffect(() => {
		if (key !== undefined) now.current?.scrollIntoView?.({ block: "nearest" });
	}, [key]);
	if (pulls === undefined) return <p className={css.none}>{t("readingList")}</p>;
	if (pulls.length === 0) {
		return (
			<div className={css.none}>
				<p>{t(isEmpty ? "nothingYet" : "nothingHere")}</p>
				{isEmpty ? (
					<button onClick={onRepositories} type="button">
						{t("addRepository")}
					</button>
				) : null}
			</div>
		);
	}
	return (
		<div aria-label={t("pulls")} className={css.pulls} role="listbox">
			{pulls.map((pull, i) => {
				const isNow = i === at;
				const key = keyOf(pull);
				const isFirst = grouped && pull.section !== pulls[i - 1]?.section;
				return (
					<div key={key} role="presentation">
						{isFirst ? (
							<h3>
								{t(`heading_${pull.section}`)}{" "}
								<span>{pulls.filter(({ section }) => section === pull.section).length}</span>
							</h3>
						) : null}
						{/* biome-ignore lint/a11y/useKeyWithClickEvents: the list takes the keys. */}
						<div
							aria-selected={isNow}
							className={css.pull}
							data-tone={pull.tone}
							onClick={() => onPick(i)}
							onDoubleClick={() => onOpen(pull)}
							ref={isNow ? now : undefined}
							role="option"
							tabIndex={-1}
						>
							<span className={css.number}>{numberOf(pull)}</span>
							<span className={css.event}>{pull.event}</span>
							<strong className={css.title}>{pull.title}</strong>
							<span className={css.where}>{pull.repo}</span>
							<span className={css.size}>
								<Size pull={pull} />
							</span>
							<span className={css.progress}>
								<Progress review={progress.get(key)} />
							</span>
							<span className={css.age}>
								<TimeAgo at={Date.parse(pull.updated) as EpochMs} />
							</span>
						</div>
					</div>
				);
			})}
		</div>
	);
}

function Size({ pull: { size, sizing } }: { readonly pull: ListPull }) {
	const { t } = useMessages(messages);
	if (sizing === true) return t("measuring");
	if (size === undefined) return null;
	const { paths, changes, untested, older } = size;
	const title = t("measured", paths, changes, untested) + (older === true ? `, ${t("measuredBefore")}` : "");
	return <span title={title}>{`${older === true ? "~" : ""}${paths}p ${changes}c ${untested}u`}</span>;
}

function Progress({ review }: { readonly review: Ongoing | undefined }) {
	const { t } = useMessages(messages);
	if (review === undefined) return null;
	if (review.sent) return t("sentReview");
	return review.total === 0 ? null : t("seenOf", review.seen, review.total);
}

const CHECKS = {
	success: "checksPass",
	failure: "checksFail",
	error: "checksFail",
	pending: "checksRun",
	expected: "checksRun",
} as const;

type DetailsProps = {
	readonly pull: ListPull;
	readonly review: Ongoing | undefined;
	readonly pending: boolean;
	readonly onRun: (command: Command) => void;
};

/** What happened to the pull request under the cursor, and what it is about. */
function Details({ pull, review, pending, onRun }: DetailsProps) {
	const { t } = useMessages(messages);
	const checks = CHECKS[pull.checks as keyof typeof CHECKS];
	const start = pull.discussion === true ? "readDiscussion" : review === undefined ? "startReview" : "carryOn";
	return (
		<section aria-label={pull.title} className={css.details}>
			<header>
				<strong>
					{numberOf(pull)} {pull.title}
				</strong>
				<span>{pull.author}</span>
				{checks === undefined ? null : <span data-checks={pull.checks}>{t(checks)}</span>}
				{pull.draft === true ? <span>{t("draft")}</span> : null}
				{pull.muted === true ? <span>{t("muted")}</span> : null}
				<span className={css.push} />
				<button onClick={() => onRun("mute")} type="button">
					{t(pull.muted === true ? "unmute" : "mute")} <kbd>m</kbd>
				</button>
				<button onClick={() => onRun("done")} type="button">
					{t(pull.section === "done" ? "notDone" : "done")} <kbd>d</kbd>
				</button>
				{pull.discussion === true ? null : (
					<button disabled={pull.sizing === true} onClick={() => onRun("size")} type="button">
						{t(pull.sizing === true ? "measuring" : "measure")} <kbd>s</kbd>
					</button>
				)}
				<button onClick={() => onRun("github")} type="button">
					{t("openOnGitHub")} <kbd>o</kbd>
				</button>
				<button data-main="" disabled={pending} onClick={() => onRun("open")} type="button">
					{t(start)} <kbd>⏎</kbd>
				</button>
			</header>
			<div className={css.about}>
				{pull.reason === undefined ? null : <p>{pull.reason}</p>}
				<ul>
					{pull.failing?.map((name) => (
						<li data-failed="" key={name}>
							✗ {name}
						</li>
					))}
					{pull.answers?.map(({ by, path, line }) => (
						<li key={`${by} ${path}:${line}`}>
							{t("answered", by, line === undefined ? path : `${path}:${line}`)}
						</li>
					))}
					{pull.commits?.map((subject) => (
						<li key={subject}>{subject}</li>
					))}
				</ul>
				{(pull.body ?? "") === "" ? null : (
					<div className={css.body}>
						<Markdown text={pull.body!} />
					</div>
				)}
			</div>
		</section>
	);
}
