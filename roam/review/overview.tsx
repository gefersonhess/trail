import { Markdown } from "@earendil-works/elanor-markdown/react";
import type { EpochMs } from "@earendil-works/pi-roam/v1";
import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { TimeAgo } from "@earendil-works/pi-roam/v1/web/sessions";
import type { About, Ai, Changed, Facts, Note } from "../trail/review-messages.ts";
import { Blocked, useAsking } from "./agent.tsx";
import { AgentOverview, isOn } from "./ai-section.tsx";
import type { ReviewClient } from "./client.ts";
import { FactsList, Why } from "./facts.tsx";
import { messages } from "./messages.ts";
import css from "./review.module.css";

export type OverviewProps = {
	readonly client: ReviewClient;
	readonly about: About;
	readonly ai: Ai | undefined;
	readonly empty: boolean;
	readonly facts: Facts | undefined;
	readonly onEntry: (entry: Changed) => void;
	readonly notes: readonly Note[];
	readonly onNote: (note: Note) => void;
	readonly onKeys: () => void;
	readonly onStart: () => void;
	readonly onScope: (scope: "uncommitted" | "branch") => void;
};

/** What the change is, before any of its code. */
export function Overview({
	client,
	about,
	ai,
	empty,
	facts,
	onEntry,
	notes,
	onNote,
	onKeys,
	onStart,
	onScope,
}: OverviewProps) {
	const { t } = useMessages(messages);
	const { pull, folder, title, problems } = about;
	return (
		<article className={css.overview}>
			<h2>{title}</h2>
			{pull === undefined ? null : (
				<p className={css.quiet}>
					{pull.url !== undefined && /^https?:\/\//.test(pull.url) ? (
						<a href={pull.url} rel="noopener noreferrer" target="_blank">
							{pull.repo}#{pull.number}
						</a>
					) : (
						`${pull.repo}#${pull.number}`
					)}{" "}
					{pull.head === undefined ? "" : `${pull.head} → ${pull.base}`}
				</p>
			)}
			{folder === undefined ? null : (
				<>
					<p className={css.quiet}>{folder.path}</p>
					<p className={css.scopes}>
						<button
							aria-pressed={folder.scope === "uncommitted"}
							onClick={() => onScope("uncommitted")}
							type="button"
						>
							{t("scopeUncommitted")}
						</button>
						{folder.trunk === undefined ? null : (
							<button aria-pressed={folder.scope === "branch"} onClick={() => onScope("branch")} type="button">
								{t("scopeBranch", folder.trunk)}
							</button>
						)}
					</p>
				</>
			)}
			{problems.map((problem) => (
				<p className={css.problem} key={problem}>
					{problem}
				</p>
			))}
			{facts === undefined ? null : <Why client={client} facts={facts} onKeys={onKeys} />}
			{ai?.missed === undefined ? null : <Missed ai={ai} client={client} missed={ai.missed} />}
			{ai?.overview === undefined ? null : <AgentOverview ai={ai} />}
			{facts === undefined ? null : <FactsList facts={facts} onEntry={onEntry} />}
			{notes.length === 0 ? null : (
				<section aria-label={t("yourNotes")} className={css.missed}>
					<h3>{t("yourNotes")}</h3>
					{notes.map((note) => (
						<button className={css.entry} key={note.id} onClick={() => onNote(note)} type="button">
							<span>
								{note.path} · {note.line}
							</span>
							<span className={css.first}>{note.body}</span>
						</button>
					))}
				</section>
			)}
			{empty ? (
				<p>{t("nothing")}</p>
			) : (
				<button onClick={onStart} type="button">
					<kbd>]s</kbd> {t("start")}
				</button>
			)}
			{pull === undefined ? null : (pull.body ?? "").trim() === "" ? (
				<p className={css.quiet}>{t("noDescription")}</p>
			) : (
				<Markdown text={pull.body!} />
			)}
		</article>
	);
}

type MissedProps = {
	readonly client: ReviewClient;
	readonly ai: Ai;
	readonly missed: NonNullable<Ai["missed"]>;
};

/** What happened since a visit that was long ago, which needs no agent, and a note on it, which does. */
function Missed({ client, ai, missed: { since, commits, comments } }: MissedProps) {
	const { t } = useMessages(messages);
	const { ask, busy, notice } = useAsking(client);
	const isWriting = isOn(ai, "note");
	return (
		<section aria-label={t("missed")} className={css.missed}>
			<h3>
				{t("missed")} <TimeAgo at={Date.parse(since) as EpochMs} />
			</h3>
			{[
				{ title: t("missedCommits", commits.length), all: commits },
				{ title: t("missedComments", comments.length), all: comments },
			].map(({ title, all }) =>
				all.length === 0 ? null : (
					<details key={title} open={all.length <= 5}>
						<summary>{title}</summary>
						<ul>
							{all.map((one, i) => (
								// biome-ignore lint/suspicious/noArrayIndexKey: two commits can have one subject, and the list never changes.
								<li key={i}>{one}</li>
							))}
						</ul>
					</details>
				),
			)}
			{ai.blocked === undefined ? (
				<div className={css.buttons}>
					<button disabled={busy || isWriting} onClick={() => ask({ kind: "note" })} type="button">
						<span className={css.agent}>◆</span> {t(isWriting ? "writingNote" : "writeNote")}
					</button>
				</div>
			) : (
				<Blocked ai={ai} client={client} />
			)}
			{notice}
		</section>
	);
}
