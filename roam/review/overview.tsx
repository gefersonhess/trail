import { Markdown } from "@earendil-works/elanor-markdown/react";
import { useMessages } from "@earendil-works/pi-roam/v1/web";
import type { About } from "../trail/review-messages.ts";
import { messages } from "./messages.ts";
import css from "./review.module.css";

export type OverviewProps = {
	readonly about: About;
	readonly empty: boolean;
	readonly onStart: () => void;
	readonly onScope: (scope: "uncommitted" | "branch") => void;
};

/** What the change is, before any of its code. */
export function Overview({ about, empty, onStart, onScope }: OverviewProps) {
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
