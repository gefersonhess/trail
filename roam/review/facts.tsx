import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { useState } from "react";
import type { Changed, Facts } from "../trail/review-messages.ts";
import type { ReviewClient } from "./client.ts";
import { messages } from "./messages.ts";
import css from "./review.module.css";
import { useAsked } from "./talk.tsx";

type WhyProps = {
	readonly client: ReviewClient;
	readonly facts: Facts;
	/** Gives the keys back to the review. */
	readonly onKeys: () => void;
};

/** Why the person is here: what the list says, and what they wrote themselves. */
export function Why({ client, facts: { reason, why }, onKeys }: WhyProps) {
	const { t } = useMessages(messages);
	const [text, setText] = useState<string>();
	const { busy, error, run } = useAsked();
	const close = () => {
		setText(undefined);
		onKeys();
	};
	const save = async () => {
		if (text === why || (await run(() => client.ask("why", { text: text ?? "" })))) close();
	};
	return (
		<section aria-label={t("whyHere")} className={css.missed}>
			<h3>{t("whyHere")}</h3>
			{text === undefined ? (
				<div className={css.reason}>
					{reason === undefined ? null : <span>{reason}</span>}
					{why === undefined ? null : <span>✎ {why}</span>}
					<button onClick={() => setText(why ?? "")} type="button">
						{t(why === undefined ? "writeWhy" : "editWhy")}
					</button>
				</div>
			) : (
				<form
					className={css.why}
					data-keep=""
					onSubmit={(event) => {
						event.preventDefault();
						void save();
					}}
				>
					<input
						aria-label={t("yourWhy")}
						// biome-ignore lint/a11y/noAutofocus: they asked for this box.
						autoFocus
						onChange={(event) => setText(event.target.value)}
						onKeyDown={(event) => {
							event.stopPropagation();
							if (event.key === "Escape") close();
						}}
						placeholder={t("yourWhy")}
						value={text}
					/>
					<button disabled={busy} type="submit">
						{t("save")}
					</button>
				</form>
			)}
			{error === undefined ? null : (
				<p className={css.problem} role="alert">
					{error}
				</p>
			)}
		</section>
	);
}

type FactsProps = { readonly facts: Facts; readonly onEntry: (entry: Changed) => void };

/** What to know before reading any code, none of it from an agent. */
export function FactsList({ facts, onEntry }: FactsProps) {
	const { t } = useMessages(messages);
	const { checks, untested, quiet, api, dependencies } = facts;
	return (
		<>
			{quiet === true ? <p>{t("quietPush")}</p> : null}
			{checks.length === 0 ? null : (
				<section aria-label={t("failingChecks")} className={css.missed}>
					<h3 className={css.problem}>{t("failingChecks")}</h3>
					<ul>
						{checks.map(({ name, url }) => (
							<li key={`${name} ${url}`}>
								{url !== undefined && /^https?:\/\//.test(url) ? (
									<a href={url} rel="noopener noreferrer" target="_blank">
										{name}
									</a>
								) : (
									name
								)}
							</li>
						))}
					</ul>
				</section>
			)}
			{untested.length === 0 ? null : (
				<p>
					{t("untestedChanges", untested.length)} <code>{untested.join(", ")}</code>
				</p>
			)}
			<Entries all={api} onEntry={onEntry} title={t("publicApi")} />
			<Entries all={dependencies} onEntry={onEntry} title={t("dependencies")} />
		</>
	);
}

const MARKS = { added: "+", removed: "−", changed: "~" } as const;

type EntriesProps = {
	readonly title: string;
	readonly all: readonly Changed[];
	readonly onEntry: FactsProps["onEntry"];
};

function Entries({ title, all, onEntry }: EntriesProps) {
	const { t } = useMessages(messages);
	if (all.length === 0) return null;
	return (
		<section aria-label={title} className={css.missed}>
			<h3>{title}</h3>
			{all.map((entry) => {
				const { change, subject, detail, before, breaking, path, line } = entry;
				return (
					<button
						className={css.entry}
						disabled={line === undefined}
						key={`${change} ${path} ${line} ${subject}`}
						onClick={() => onEntry(entry)}
						type="button"
					>
						<span>
							{MARKS[change]} {subject}
							{breaking === true ? <span className={css.problem}>{t("breaking")}</span> : null}
							<span className={css.size}>{line === undefined ? path : `${path}:${line}`}</span>
						</span>
						{before === undefined ? null : <span className={css.first}>− {before}</span>}
						{detail === undefined ? null : <span className={css.first}>+ {detail}</span>}
					</button>
				);
			})}
		</section>
	);
}
