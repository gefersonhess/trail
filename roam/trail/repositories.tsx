import {
	ActionRow,
	CheckRow,
	type Held,
	PickRow,
	RowHeading,
	RowList,
	RowNote,
	SwitchRow,
	useHeld,
	useMessages,
} from "@earendil-works/pi-roam/v1/web";
import { type FormEvent, type KeyboardEvent, useEffect, useRef, useState, useSyncExternalStore } from "react";
import look from "../review/review.module.css";
import css from "./list.module.css";
import type { ListClient } from "./list-client.ts";
import type { Alert, ListAnswers, ListHost, ListRepo } from "./list-messages.ts";
import { messages } from "./messages.ts";
import { MyTrail } from "./own.ts";
import { HostToken } from "./token-form.tsx";

const HOSTS = ["hosts", "terminal"] as const;
const ALERTS = [
	["requests", "alertRequests"],
	["replies", "alertReplies"],
	["pushes", "alertPushes"],
] as const satisfies readonly (readonly [Alert, string])[];

type RepositoriesProps = {
	readonly client: ListClient;
	readonly mine: Held<typeof MyTrail>;
	readonly onBack: () => void;
};
type Picked = { readonly host: string; readonly repo?: string };
type Change = (method: keyof ListAnswers, params: object) => Promise<boolean>;

/** The repositories a person follows, and what they want to hear of each. */
export function Repositories({ client, mine, onBack }: RepositoriesProps) {
	const { t } = useMessages(messages);
	const { hosts = [] } = useSyncExternalStore(client.subscribe, client.known);
	const [picked, setPicked] = useState<Picked>();
	const [failed, setFailed] = useState<string>();
	const root = useRef<HTMLDivElement>(null);
	useEffect(() => root.current?.focus({ preventScroll: true }), []);

	const host = hosts.find(({ name }) => name === picked?.host) ?? hosts.find(({ listed }) => listed) ?? hosts[0];
	const repo = host?.repos.find(({ name }) => name === picked?.repo) ?? host?.repos[0];
	const change: Change = (method, params) => {
		setFailed(undefined);
		return client.ask(method, params).then(
			() => true,
			(error: Error) => {
				setFailed(error.message);
				return false;
			},
		);
	};
	const keydown = (event: KeyboardEvent) => {
		if (event.key !== "Escape" || (event.target as Element).closest("input, textarea") !== null) return;
		event.preventDefault();
		onBack();
	};
	return (
		// biome-ignore lint/a11y/noStaticElementInteractions: escape goes back from anywhere in it.
		<div
			className={`${look.look} ${look.review}`}
			onKeyDown={keydown}
			ref={root}
			// biome-ignore lint/a11y/noNoninteractiveTabindex: it takes the key.
			tabIndex={0}
		>
			<header className={look.head}>
				<strong>
					{t("pulls")} › {t("repositories")}
				</strong>
				<span className={look.busy} />
				<button onClick={onBack} type="button">
					{t("backToList")} <kbd>esc</kbd>
				</button>
			</header>
			{failed === undefined ? null : (
				<p className={css.problem} role="alert">
					{failed}
				</p>
			)}
			<div className={look.body}>
				<nav aria-label={t("repositories")} className={css.side}>
					{hosts.map((one) => (
						<HostRepos change={change} host={one} key={one.name} now={repo} onPick={setPicked} />
					))}
				</nav>
				<main className={css.settings} data-roam="">
					{host === undefined ? null : repo === undefined ? (
						<p>{t("pickRepository")}</p>
					) : (
						<RepoSettings change={change} host={host.name} key={`${host.name}/${repo.name}`} repo={repo} />
					)}
					{host === undefined ? null : <HostSettings change={change} host={host} key={host.name} mine={mine} />}
				</main>
			</div>
		</div>
	);
}

type HostReposProps = {
	readonly host: ListHost;
	readonly now: ListRepo | undefined;
	readonly change: Change;
	readonly onPick: (picked: Picked) => void;
};

function HostRepos({ host: { name: host, repos }, now, change, onPick }: HostReposProps) {
	const { t } = useMessages(messages);
	const [name, setName] = useState("");
	const add = (event: FormEvent) => {
		event.preventDefault();
		const repo = name.trim();
		void change("follow", { host, repo }).then((done) => {
			if (!done) return;
			setName("");
			onPick({ host, repo });
		});
	};
	return (
		<>
			<h2>{host}</h2>
			{repos.map((repo) => (
				<button
					aria-current={repo === now ? "true" : undefined}
					className={css.row}
					key={repo.name}
					onClick={() => onPick({ host, repo: repo.name })}
					type="button"
				>
					<span>{repo.name}</span>
					<span className={css.count}>{repo.watch === "involved" ? t("onlyMine") : ""}</span>
				</button>
			))}
			<form className={css.add} onSubmit={add}>
				<input
					aria-label={`${t("addRepository")}: ${host}`}
					onChange={(event) => setName(event.target.value)}
					onFocus={() => onPick({ host })}
					placeholder={t("repositoryName")}
					required
					type="text"
					value={name}
				/>
				<button type="submit">{t("follow")}</button>
			</form>
		</>
	);
}

type RepoSettingsProps = { readonly host: string; readonly repo: ListRepo; readonly change: Change };

function RepoSettings({ host, repo, change }: RepoSettingsProps) {
	const { t } = useMessages(messages);
	const set = (what: Partial<ListRepo>) => void change("repo", { host, repo: repo.name, ...what });
	return (
		<>
			<RowHeading>{repo.name}</RowHeading>
			<RowList>
				<PickRow
					description={t("watchNote")}
					label={t("watch")}
					onPick={(watch) => set({ watch })}
					options={[
						{ value: "all", label: t("watchAll") },
						{ value: "involved", label: t("onlyMine") },
					]}
					value={repo.watch}
				/>
				<SwitchRow
					checked={repo.drafts}
					description={t("showDraftsNote")}
					label={t("showDrafts")}
					onChange={(drafts) => set({ drafts })}
				/>
				<SwitchRow
					checked={repo.discussions}
					description={t("followDiscussionsNote")}
					label={t("followDiscussions")}
					onChange={(discussions) => set({ discussions })}
				/>
			</RowList>
			<RowHeading>{t("alertAbout")}</RowHeading>
			<RowList>
				{ALERTS.map(([alert, name]) => (
					<CheckRow
						checked={repo.notify.includes(alert)}
						key={alert}
						label={t(name)}
						onChange={(on) =>
							set({
								notify: ALERTS.flatMap(([one]) =>
									(one === alert ? on : repo.notify.includes(one)) ? [one] : [],
								),
							})
						}
					/>
				))}
			</RowList>
			<RowNote>{t("alertNote")}</RowNote>
			<RowList>
				<ActionRow
					label={t("stopFollowing", repo.name)}
					onChoose={() => void change("unfollow", { host, repo: repo.name })}
				/>
			</RowList>
		</>
	);
}

type HostSettingsProps = {
	readonly host: ListHost;
	readonly mine: Held<typeof MyTrail>;
	readonly change: Change;
};

function HostSettings({ host: { name, ai, listed }, mine, change }: HostSettingsProps) {
	const { t } = useMessages(messages);
	const hold = useHeld(MyTrail, {}, HOSTS);
	const tokens = hold.kind === "ready" ? hold.held.data : undefined;
	const token = tokens?.hosts.find(({ host }) => host === name);
	return (
		<>
			<RowHeading>{t("everythingOn", name)}</RowHeading>
			<RowList>
				<SwitchRow
					checked={ai}
					description={t("codeToAgentNote")}
					label={t("codeToAgent")}
					onChange={(on) => void change("host", { host: name, ai: on })}
				/>
			</RowList>
			{tokens?.terminal === true ? (
				<RowNote>{t("terminalSignIn")}</RowNote>
			) : token === undefined ? null : (
				<div className={css.token}>
					<HostToken host={token} mine={mine} />
					<RowNote>{t("tokenNote")}</RowNote>
				</div>
			)}
			{listed ? (
				<RowList>
					<ActionRow label={t("stopHost", name)} onChoose={() => void change("forgetHost", { host: name })} />
				</RowList>
			) : null}
		</>
	);
}
