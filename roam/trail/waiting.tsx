import { homePath, navigate, type RequestFormProps, useHeld, useMessages } from "@earendil-works/pi-roam/v1/web";
import type { ReactNode } from "react";
import { messages } from "./messages.ts";
import { MyTrail, TrailApp } from "./own.ts";
import css from "./trail.module.css";

/** How many pull requests the inbox row names. */
const NAMED = 5;
const WAITING = ["waiting"] as const;
type Answer = { readonly tomorrow: boolean };

/** What needs the person now, which may be more than when the row came. */
function useWaiting() {
	const hold = useHeld(MyTrail, {}, WAITING);
	return hold.kind === "ready" ? hold.held.data.waiting : undefined;
}

export function WaitingCount({ input }: { readonly input: { readonly count: number } }): ReactNode {
	const { t } = useMessages(messages);
	return t("waiting", (useWaiting() ?? input).count);
}

/** The row's own answers: to the Reviews page, or a new row tomorrow. */
export function WaitingForm({ answer, canAnswer, pending }: RequestFormProps<{ readonly count: number }, Answer>) {
	const { t } = useMessages(messages);
	const now = useWaiting();
	const open = async () => {
		await answer({ tomorrow: false });
		navigate(homePath([], TrailApp));
	};
	return (
		<div className={css.waiting}>
			<ul>
				{now?.first.slice(0, NAMED).map(({ name, title, reason }) => (
					<li key={name}>
						<span className={css.about}>{name}</span> {title} <span className={css.about}>{reason}</span>
					</li>
				))}
			</ul>
			{canAnswer ? (
				<span className={css.answers}>
					<button disabled={pending} onClick={() => void open()} type="button">
						{t("openReviews")}
					</button>
					<button disabled={pending} onClick={() => void answer({ tomorrow: true })} type="button">
						{t("tomorrow")}
					</button>
				</span>
			) : null}
		</div>
	);
}
