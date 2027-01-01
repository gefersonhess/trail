import { type Held, type ThingViewProps, useAction, useHeld, useMessages } from "@earendil-works/pi-roam/v1/web";
import { useEffect, useState } from "react";
import { MyTrail } from "../trail/own.ts";
import type { ReviewTarget } from "../trail/review-messages.ts";
import { tabId } from "../trail/tab.ts";
import { ReviewClient } from "./client.ts";
import type { ReviewKind } from "./contract.ts";
import { messages } from "./messages.ts";
import css from "./review.module.css";
import { Review } from "./review.tsx";

const NOTHING = [] as const;

/** An ongoing review, as the page Pi Roam shows for it. */
export function ReviewPage({ held }: ThingViewProps<typeof ReviewKind, readonly ["target"]>) {
	const { t } = useMessages(messages);
	const mine = useHeld(MyTrail, {}, NOTHING);
	const [opened, setOpened] = useState(0);
	if (mine.kind !== "ready") {
		return <p className={css.wait}>{t(mine.kind === "loading" ? "connecting" : "noTrail")}</p>;
	}
	return <Opened key={opened} mine={mine.held} onAgain={() => setOpened(opened + 1)} target={held.data.target} />;
}

type OpenedProps = {
	readonly mine: Held<typeof MyTrail>;
	readonly target: ReviewTarget;
	readonly onAgain: () => void;
};

function Opened({ mine, target, onAgain }: OpenedProps) {
	const action = useAction(mine);
	const [client] = useState(
		() => new ReviewClient((ctx) => mine.plain.review({ tab: tabId(), target }, ctx), action.overlap),
	);
	useEffect(() => {
		client.start();
		return () => client.stop();
	}, [client]);
	return <Review client={client} onAgain={onAgain} />;
}
