import { type AppProps, type Held, useAction, useHeld, useMessages } from "@earendil-works/pi-roam/v1/web";
import { type FormEvent, useEffect, useEffectEvent, useState } from "react";
import { FileDiffView } from "./file-diff-view.tsx";
import { messages } from "./messages.ts";
import { type OpenedReview, Reviewer } from "./own.ts";
import type { Range, TrailRoute } from "./route.ts";
import css from "./trail.module.css";

const NO_READ = [] as const;

export function TrailAppView({ route }: AppProps<TrailRoute>) {
	const { t } = useMessages(messages);
	const hold = useHeld(Reviewer, {}, NO_READ);
	if (hold.kind === "loading") return null;
	if (hold.kind !== "ready") {
		return (
			<div className={css.app}>
				<p className={css.notice}>{t("ownerOnly")}</p>
			</div>
		);
	}
	if (route.value === null) return <OpenForm onOpen={(range) => route.go({ range })} />;
	const { range, path } = route.value;
	return (
		<Review
			key={JSON.stringify(range)}
			reviewer={hold.held}
			range={range}
			path={path}
			onPick={(next) => route.go({ range, path: next })}
			onLeave={() => route.go(null)}
		/>
	);
}

function OpenForm({ onOpen }: { readonly onOpen: (range: Range) => void }) {
	const { t } = useMessages(messages);
	const [range, setRange] = useState<Range>({ repo: "", base: "main", head: "HEAD" });
	const submit = (event: FormEvent) => {
		event.preventDefault();
		onOpen({ repo: range.repo.trim(), base: range.base.trim(), head: range.head.trim() });
	};
	return (
		<div className={css.app}>
			<form className={css.form} onSubmit={submit}>
				<h1>{t("app")}</h1>
				{(["repo", "base", "head"] as const).map((field) => (
					<label key={field}>
						{t(field)}
						<input
							required
							value={range[field]}
							placeholder={field === "repo" ? "/home/you/work/api" : undefined}
							onChange={(event) => setRange({ ...range, [field]: event.target.value })}
						/>
					</label>
				))}
				<button type="submit">{t("open")}</button>
			</form>
		</div>
	);
}

type ReviewProps = {
	readonly reviewer: Held<typeof Reviewer>;
	readonly range: Range;
	readonly path: string | undefined;
	readonly onPick: (path: string) => void;
	readonly onLeave: () => void;
};

function Review({ reviewer, range, path, onPick, onLeave }: ReviewProps) {
	const { t } = useMessages(messages);
	const action = useAction(reviewer);
	const [opened, setOpened] = useState<OpenedReview>();
	const open = useEffectEvent(async (current: () => boolean) => {
		const result = await action.overlap((ctx) => reviewer.plain.open(range, ctx));
		if (result.kind === "done" && current()) setOpened(result.value);
	});
	const [attempt, setAttempt] = useState(0);
	// biome-ignore lint/correctness/useExhaustiveDependencies: a new attempt opens the review again.
	useEffect(() => {
		let current = true;
		void open(() => current);
		return () => {
			current = false;
		};
	}, [attempt]);
	const openAgain = () => {
		setOpened(undefined);
		setAttempt((n) => n + 1);
	};

	const file = opened?.files.find((changed) => changed.path === path);
	return (
		<div className={css.app}>
			<header className={css.header}>
				<strong>{t("app")}</strong>
				<span className={css.range}>
					{range.repo} {range.base}..{range.head}
				</span>
				<button type="button" onClick={onLeave}>
					{t("newReview")}
				</button>
			</header>
			{opened === undefined ? (
				action.error === undefined ? (
					<p className={css.notice}>{t("opening")}</p>
				) : (
					<Failure text={action.error} onRetry={openAgain} />
				)
			) : (
				<main className={css.panes}>
					<nav className={css.files}>
						<h2>{opened.files.length === 0 ? t("noFiles") : t("files", opened.files.length)}</h2>
						<ul>
							{opened.files.map((changed) => (
								<li key={changed.path}>
									<button
										type="button"
										aria-current={changed.path === path}
										title={
											changed.oldPath === undefined ? changed.path : `${changed.oldPath} → ${changed.path}`
										}
										onClick={() => onPick(changed.path)}
									>
										<span className={css.status}>{changed.status[0]!.toUpperCase()}</span>
										<span className={css.path}>{changed.path}</span>
									</button>
								</li>
							))}
						</ul>
					</nav>
					<section className={css.diff} aria-label={path}>
						{file === undefined ? (
							opened.files.length > 0 && <p className={css.notice}>{t("pickFile")}</p>
						) : file.binary ? (
							<p className={css.notice}>{t("binaryFile")}</p>
						) : (
							<FileDiffView
								key={`${opened.review} ${file.path}`}
								reviewer={reviewer}
								review={opened.review}
								path={file.path}
								onOpenAgain={openAgain}
							/>
						)}
					</section>
				</main>
			)}
		</div>
	);
}

export function Failure({ text, onRetry }: { readonly text: string; readonly onRetry: () => void }) {
	const { t } = useMessages(messages);
	return (
		<div className={css.failure} role="alert">
			<pre>{text}</pre>
			<button type="button" onClick={onRetry}>
				{t("openAgain")}
			</button>
		</div>
	);
}
