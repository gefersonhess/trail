import { BACKGROUND_CONTEXT, type SessionId } from "@earendil-works/pi-roam/v1";
import { RowNote, useHeld, useMessages } from "@earendil-works/pi-roam/v1/web";
import type { SharePartProps } from "@earendil-works/pi-roam/v1/web/things";
import type { EntryRendererProps, SidePartProps } from "@earendil-works/pi-roam/v1/web/transcript";
import { useEffect, useEffectEvent, useState } from "react";
import { messages } from "./messages.ts";
import { type DiscussedData, MyTrail } from "./own.ts";
import { Screen } from "./screen.tsx";
import { TokenForm } from "./token-form.tsx";
import css from "./trail.module.css";

const HOSTS = ["hosts", "terminal"] as const;
const WAITING = ["waiting"] as const;

export function TrailAppView() {
	const hold = useHeld(MyTrail, {}, WAITING);
	const mine = hold.kind === "ready" ? hold.held : undefined;
	const waiting = mine?.data.waiting;
	const saw = useEffectEvent(() => {
		if (document.visibilityState === "visible") mine?.plain.sawReviews(BACKGROUND_CONTEXT).catch(() => {});
	});
	// Whoever looks at the reviews needs no inbox row about them, also when more come.
	useEffect(() => {
		if (waiting === undefined) return;
		saw();
		const again = () => saw();
		document.addEventListener("visibilitychange", again);
		return () => document.removeEventListener("visibilitychange", again);
	}, [waiting]);
	return <Trail />;
}

/** Trail beside a session's chat, where the person can discuss the review with the session's agent. */
export const TrailPaneView = ({ session }: Pick<SidePartProps<undefined>, "session">) => (
	<Trail key={session} session={session} />
);

function Trail({ session }: { readonly session?: SessionId }) {
	const { t } = useMessages(messages);
	const hold = useHeld(MyTrail, {}, HOSTS);
	const [without, setWithout] = useState(false);
	const [opened, setOpened] = useState(0);
	if (hold.kind === "loading") return null;
	if (hold.kind !== "ready") return <p className={css.said}>{t("peopleOnly")}</p>;
	const { hosts, terminal } = hold.held.data;
	// A session's own changes need no token.
	if (!terminal && !without && session === undefined && !hosts.some(({ saved }) => saved)) {
		return (
			<div className={css.first}>
				<h1>{t("app")}</h1>
				<p>{t("tokensNeeded")}</p>
				<TokenForm hosts={hosts} mine={hold.held} />
				<button onClick={() => setWithout(true)} type="button">
					{t("start")}
				</button>
			</div>
		);
	}
	return (
		<Screen key={opened} mine={hold.held} onAgain={() => setOpened(opened + 1)} session={session} tab={tabId()} />
	);
}

/** The person's section under Your preferences. */
export function TokensSection() {
	const { t } = useMessages(messages);
	const hold = useHeld(MyTrail, {}, HOSTS);
	if (hold.kind === "loading") return null;
	if (hold.kind !== "ready") return <p>{t("peopleOnly")}</p>;
	if (hold.held.data.terminal) return <p>{t("terminalSignIn")}</p>;
	return <TokenForm hosts={hold.held.data.hosts} mine={hold.held} />;
}

const DISCUSSED_IN = ["discussedIn"] as const;

/** Atop a session's Share, once the person has sent code there. */
export function SharedCodeNote({ workspace, thing }: SharePartProps) {
	const { t } = useMessages(messages);
	const hold = useHeld(MyTrail, {}, DISCUSSED_IN);
	if (hold.kind !== "ready") return null;
	const sent: readonly string[] = hold.held.data.discussedIn;
	return thing === undefined && sent.includes(workspace) ? <RowNote>{t("sharedCode")}</RowNote> : null;
}

/** A message sent from trail, in the session's transcript. */
export function DiscussedBody({ entry }: Pick<EntryRendererProps<DiscussedData>, "entry">) {
	const { t } = useMessages(messages);
	const { pull, title, url, about, material, text } = entry.data;
	const name = `${pull} ${title}`.trim();
	return (
		<div className={css.discussed}>
			<p className={css.about}>
				{url !== undefined && /^https?:\/\//.test(url) ? (
					<a href={url} rel="noopener noreferrer" target="_blank">
						{name}
					</a>
				) : (
					name
				)}
				{` · ${about}`}
			</p>
			<p>{text}</p>
			<details>
				<summary>{t("sentCode")}</summary>
				<pre>{material}</pre>
			</details>
		</div>
	);
}

const TAB_KEY = "gefersonhess.trail.tab";

/** This tab's name for its screen, the same after a reload. */
function tabId(): string {
	const kept = sessionStorage.getItem(TAB_KEY);
	if (kept !== null) return kept;
	const made = crypto.randomUUID();
	sessionStorage.setItem(TAB_KEY, made);
	return made;
}
