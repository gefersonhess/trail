import { NAME_MAX, type ThingId } from "@earendil-works/pi-roam/v1";
import { type Held, type ThingViewProps, useAction, useHeld, useMessages } from "@earendil-works/pi-roam/v1/web";
import type { SidePartProps } from "@earendil-works/pi-roam/v1/web/transcript";
import { useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { MyTrail } from "../trail/own.ts";
import type { ReviewTarget } from "../trail/review-messages.ts";
import { tabId } from "../trail/tab.ts";
import { ReviewClient } from "./client.ts";
import { MyReviews, type ReviewKind } from "./contract.ts";
import { messages } from "./messages.ts";
import { seenOf, stopSeen } from "./model.ts";
import css from "./review.module.css";
import { Review } from "./review.tsx";
import { countsOf } from "./writing.ts";

const NOTHING = [] as const;
const TELL_MS = 1_000;

/** An ongoing review, as the page Pi Roam shows for it. */
export function ReviewPage({ held, thing }: ThingViewProps<typeof ReviewKind, readonly ["target"]>) {
	const { t } = useMessages(messages);
	const mine = useHeld(MyTrail, {}, NOTHING);
	const [opened, setOpened] = useState(0);
	if (mine.kind !== "ready") {
		return <p className={css.wait}>{t(mine.kind === "loading" ? "connecting" : "noTrail")}</p>;
	}
	return (
		<Opened
			key={opened}
			mine={mine.held}
			onAgain={() => setOpened(opened + 1)}
			target={held.data.target}
			thing={thing}
		/>
	);
}

/** The review of what a session's agent changed, in a tab beside its chat. */
export function SessionReview({ session }: SidePartProps<undefined>) {
	const { t } = useMessages(messages);
	const trail = useHeld(MyTrail, {}, NOTHING);
	const reviews = useHeld(MyReviews, {}, NOTHING);
	const held = reviews.kind === "ready" ? reviews.held : undefined;
	const { overlap, error } = useAction(held);
	const [thing, setThing] = useState<ThingId>();
	const [opened, setOpened] = useState(0);
	const target = useMemo(() => ({ session }), [session]);
	useEffect(() => {
		if (held === undefined) return;
		void overlap((ctx) => held.plain.open({ target, name: t("sessionChanges") }, ctx)).then((asked) => {
			if (asked.kind === "done") setThing(asked.value.thing);
		});
	}, [held, overlap, target, t]);
	if (trail.kind !== "ready" || thing === undefined) {
		const gone = trail.kind !== "ready" && trail.kind !== "loading";
		return <p className={css.wait}>{error ?? t(gone ? "noTrail" : "connecting")}</p>;
	}
	return (
		<Opened
			key={opened}
			mine={trail.held}
			beside
			onAgain={() => setOpened(opened + 1)}
			target={target}
			thing={thing}
		/>
	);
}

type OpenedProps = {
	readonly mine: Held<typeof MyTrail>;
	readonly thing: ThingId;
	readonly target: ReviewTarget;
	readonly onAgain: () => void;
	readonly beside?: boolean;
};

function Opened({ mine, thing, target, onAgain, beside = false }: OpenedProps) {
	const action = useAction(mine);
	const [client] = useState(
		() => new ReviewClient((ctx) => mine.plain.review({ tab: tabId(), target }, ctx), action.overlap),
	);
	useEffect(() => {
		client.start();
		return () => client.stop();
	}, [client]);
	return (
		<>
			<Progress client={client} thing={thing} />
			<Review beside={beside} client={client} onAgain={onAgain} thing={thing} />
		</>
	);
}

/** Tells the person's list of reviews what this one is called, and how much of it they have seen. */
function Progress({ client, thing }: { readonly client: ReviewClient; readonly thing: ThingId }) {
	const mine = useHeld(MyReviews, {}, NOTHING);
	const held = mine.kind === "ready" ? mine.held : undefined;
	const { overlap } = useAction(held);
	const { about, outline, marks, threads, drafts, ai } = useSyncExternalStore(client.subscribe, client.known);
	const name = about?.pull === undefined ? about?.title : `#${about.pull.number} ${about.title}`;
	const over = about?.pull?.state === "MERGED" || about?.pull?.state === "CLOSED";
	const seen = seenOf(marks);
	const total = outline?.stops.length ?? 0;
	const done = outline?.stops.filter((stop) => stopSeen(outline, stop, seen)).length ?? 0;
	const { waiting, drafts: written, sent, suggested } = countsOf(threads, drafts, ai);
	useEffect(() => {
		if (held === undefined || name === undefined || name === "" || about?.status !== "ready") return;
		const timer = setTimeout(
			() =>
				void overlap((ctx) =>
					held.plain.tell(
						{
							thing,
							name: name.slice(0, NAME_MAX),
							seen: done,
							total,
							waiting,
							drafts: written,
							suggested,
							sent,
							over,
						},
						ctx,
					),
				),
			TELL_MS,
		);
		return () => clearTimeout(timer);
	}, [held, overlap, thing, name, about?.status, done, total, waiting, written, suggested, sent, over]);
	return null;
}
