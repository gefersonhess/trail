import type { EpochMs } from "@earendil-works/pi-roam/v1";
import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { TimeAgo } from "@earendil-works/pi-roam/v1/web/sessions";
import { useImperativeHandle, useState, useSyncExternalStore } from "react";
import type { Commit, Commits } from "../trail/review-messages.ts";
import { messages } from "./messages.ts";
import css from "./review.module.css";
import { List, type SectionProps, usePicked } from "./section.tsx";
import type { Listed } from "./writing.ts";

const between = ({ commits }: Commits, first: string, last: string): readonly Commit[] => {
	const at = [first, last].map((id) => commits.findIndex((one) => one.id === id));
	return commits.slice(Math.min(...at), Math.max(...at) + 1);
};

/** How many commits are on screen. */
export const sizeOfRun = (of: Commits): number =>
	of.run === undefined ? of.commits.length : between(of, of.run.first, of.run.last).length;

function groupsOf({ commits, since }: Commits): readonly Listed<Commit>[] {
	if (since === undefined) return [{ group: "everyCommit", items: commits }];
	const from = commits.length - since;
	return [
		{ group: "reviewedBefore", items: commits.slice(0, from) },
		{ group: "sinceReview", items: commits.slice(from) },
	].filter(({ items }) => items.length > 0);
}

const NONE: Commits = { commits: [] };

/** The commits of the change, to review one or a run of them. */
export function CommitsSection({ client, onCommits, ref }: SectionProps) {
	const { t } = useMessages(messages);
	const { commits = NONE } = useSyncExternalStore(client.subscribe, client.known);
	const { picked, pick, move } = usePicked<Commit>(groupsOf(commits));
	const [mark, setMark] = useState<string>();
	const marked = picked === undefined ? [] : between(commits, mark ?? picked.id, picked.id);
	const shown = commits.run && between(commits, commits.run.first, commits.run.last);
	const toggleMark = () => setMark(mark === undefined ? picked?.id : undefined);
	const review = () => {
		if (marked.length > 0) onCommits({ first: marked[0]!.id, last: marked.at(-1)!.id });
	};
	useImperativeHandle(ref, () => ({
		run: (command) => {
			if (move(command)) return true;
			if (command === "open") review();
			else if (command === "select") toggleMark();
			else if (command === "escape" && mark !== undefined) setMark(undefined);
			else return false;
			return true;
		},
	}));
	return (
		<div className={css.section}>
			<List
				extra={<span className={css.size}>{t("oldestFirst")}</span>}
				groups={groupsOf(commits)}
				marked={new Set(marked.map(({ id }) => id))}
				none=""
				onPick={pick}
				picked={picked?.id}
				row={(commit) => ({
					name: commit.subject,
					end: <span className={css.size}>{shown?.includes(commit) === true ? t("onScreen") : ""}</span>,
					text: `${commit.short} ${commit.author}`,
				})}
				title={t("commits")}
			/>
			{picked === undefined ? null : (
				<div className={css.detail}>
					{marked.map((commit) => (
						<div className={css.commit} key={commit.id}>
							<strong>{commit.subject}</strong>
							<span>
								<code>{commit.short}</code> {commit.author} <TimeAgo at={Date.parse(commit.date) as EpochMs} />
								{commit.merge === true ? `, ${t("mergeCommit")}` : ""}
							</span>
						</div>
					))}
					<div className={css.buttons}>
						<button data-main="" onClick={review} type="button">
							{t("reviewCommits", marked.length)} <kbd>⏎</kbd>
						</button>
						<button aria-pressed={mark !== undefined} onClick={toggleMark} type="button">
							{t(mark === undefined ? "markCommits" : "markingCommits")} <kbd>V</kbd>
						</button>
						{commits.run === undefined ? null : (
							<button onClick={() => onCommits()} type="button">
								{t("allCommits")} <kbd>a</kbd>
							</button>
						)}
					</div>
					<p className={css.quiet}>{t("commitsKeep")}</p>
				</div>
			)}
		</div>
	);
}
