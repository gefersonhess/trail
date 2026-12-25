import { useHeld, useMessages } from "@earendil-works/pi-roam/v1/web";
import { useState } from "react";
import { messages } from "./messages.ts";
import { MyTrail } from "./own.ts";
import { Screen } from "./screen.tsx";
import { TokenForm } from "./token-form.tsx";
import css from "./trail.module.css";

const HOSTS = ["hosts"] as const;

export function TrailAppView() {
	const { t } = useMessages(messages);
	const hold = useHeld(MyTrail, {}, HOSTS);
	const [without, setWithout] = useState(false);
	const [opened, setOpened] = useState(0);
	if (hold.kind === "loading") return null;
	if (hold.kind !== "ready") return <p className={css.said}>{t("peopleOnly")}</p>;
	const { hosts } = hold.held.data;
	if (!without && !hosts.some(({ saved }) => saved)) {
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
	return <Screen key={opened} mine={hold.held} onAgain={() => setOpened(opened + 1)} tab={tabId()} />;
}

/** The person's section under Your preferences. */
export function TokensSection() {
	const { t } = useMessages(messages);
	const hold = useHeld(MyTrail, {}, HOSTS);
	if (hold.kind === "loading") return null;
	if (hold.kind !== "ready") return <p>{t("peopleOnly")}</p>;
	return <TokenForm hosts={hold.held.data.hosts} mine={hold.held} />;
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
