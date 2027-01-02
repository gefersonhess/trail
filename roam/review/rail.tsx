import { SideNavigation } from "@earendil-works/elanor-react";
import { sessionOf, type ThingId, type WorkspaceId } from "@earendil-works/pi-roam/v1";
import { SessionWorkspace } from "@earendil-works/pi-roam/v1/sessions";
import {
	homePath,
	navigate,
	useAction,
	useHeld,
	useLinkHref,
	useLinks,
	useMessages,
	usePageView,
} from "@earendil-works/pi-roam/v1/web";
import { Fragment, type MouseEvent, useState } from "react";
import { MyTrail, TrailApp } from "../trail/own.ts";
import { MyReviews, type Ongoing } from "./contract.ts";
import { messages } from "./messages.ts";
import css from "./rail.module.css";
import { useRailSlotRef } from "./rail-slot.ts";
import { type Section, showSection, useSection } from "./sections.ts";
import { ReviewPullCommand, ReviewSessionCommand } from "./start.tsx";

const REVIEWS = ["reviews", "shelf"] as const;
const WAITING = ["waiting"] as const;
const OPEN = "gefersonhess.review.open";

/** Trail in Pi Roam's sidebar: how many reviews are going on, and each of them. */
export function TrailSection(_props: { readonly root: WorkspaceId }) {
	const { t } = useMessages(messages);
	const mine = useHeld(MyReviews, {}, REVIEWS);
	const trail = useHeld(MyTrail, {}, WAITING);
	const action = useAction(mine.kind === "ready" ? mine.held : undefined);
	const href = useLinkHref();
	const links = useLinks();
	const page = usePageView();
	const shown = page.kind === "app" || page.kind === "target" ? page.target : undefined;
	const session = shown?.kind === "workspace" && isSession(page) ? sessionOf(shown.workspace) : undefined;
	const [open, setOpen] = useState(() => localStorage.getItem(OPEN) !== "no");
	if (mine.kind !== "ready") return null;
	const { reviews, shelf } = mine.held.data;
	const waiting = trail.kind === "ready" ? trail.held.data.waiting.first : [];
	const needsYou = ({ target: { pull }, waiting: threads }: Ongoing) =>
		threads > 0 ||
		(pull !== undefined &&
			waiting.some(
				(one) => one.pull?.host === pull.host && one.pull.repo === pull.repo && one.pull.number === pull.number,
			));
	const { plain } = mine.held;
	const remove = ({ thing }: Ongoing) => void action.run((ctx) => plain.remove({ thing }, ctx));
	/** The pull requests show in the person's own place, whose sidebar stays, or else as an app of their own. */
	const openPulls = (event: MouseEvent) => {
		if (event.metaKey || event.ctrlKey || event.shiftKey) return;
		event.preventDefault();
		void action
			.run((ctx) => plain.place({}, ctx))
			.then((asked) =>
				asked.kind === "done"
					? links.open({ kind: "workspace", workspace: asked.value.workspace })
					: navigate(homePath([], TrailApp)),
			);
	};
	const toggle = () => {
		localStorage.setItem(OPEN, open ? "no" : "yes");
		setOpen(!open);
	};
	return (
		<SideNavigation.Root aria-label={t("trail")}>
			<ReviewPullCommand />
			{session === undefined ? null : <ReviewSessionCommand session={session} />}
			<SideNavigation.List>
				<SideNavigation.Item className={css.row}>
					<button
						aria-expanded={open}
						aria-label={t("ongoing")}
						className={css.fold}
						disabled={reviews.length === 0}
						onClick={toggle}
						type="button"
					>
						{reviews.length === 0 ? "" : open ? "▾" : "▸"}
					</button>
					<SideNavigation.Link
						active={shelf !== null && shown?.kind === "workspace" && shown.workspace === shelf}
						className={css.link}
						href={
							shelf === null ? href(homePath([], TrailApp)) : links.href({ kind: "workspace", workspace: shelf })
						}
						onClick={openPulls}
					>
						<strong>{t("trail")}</strong>
						<span className={css.end}>
							{reviews.some(needsYou) ? <Dot /> : null}
							{reviews.length}
						</span>
					</SideNavigation.Link>
				</SideNavigation.Item>
				{open
					? reviews.map((review) => (
							<Fragment key={review.thing}>
								<SideNavigation.Item className={css.row}>
									<SideNavigation.Link
										active={shown?.kind === "thing" && shown.thing === review.thing}
										className={`${css.link} ${css.review}`}
										href={links.href({ kind: "thing", workspace: review.workspace, thing: review.thing })}
										onClick={() => showSection(review.thing, "code")}
										title={review.name}
									>
										<span className={css.name}>{review.name}</span>
										<span className={css.end}>
											{needsYou(review) ? <Dot /> : null}
											{review.sent
												? t("sentRow")
												: review.total === 0
													? ""
													: t("progress", review.seen, review.total)}
										</span>
									</SideNavigation.Link>
									<button
										aria-label={`${t("remove")}: ${review.name}`}
										className={css.remove}
										onClick={() => remove(review)}
										title={t("remove")}
										type="button"
									>
										×
									</button>
								</SideNavigation.Item>
								{shown?.kind === "thing" && shown.thing === review.thing ? (
									<>
										<SectionRow
											count={review.suggested === 0 ? "" : t("suggestedRow", review.suggested)}
											section="ai"
											thing={review.thing}
										/>
										{review.target.pull === undefined ? null : (
											<SectionRow
												count={review.waiting === 0 ? "" : t("waitingRow", review.waiting)}
												needsYou={review.waiting > 0}
												section="threads"
												thing={review.thing}
											/>
										)}
										<SectionRow
											count={review.drafts === 0 ? "" : t("draftsRow", review.drafts)}
											section="comments"
											thing={review.thing}
										/>
										<PathSlot thing={review.thing} />
									</>
								) : null}
							</Fragment>
						))
					: null}
			</SideNavigation.List>
		</SideNavigation.Root>
	);
}

/** Where the review on screen can put its call path. */
const PathSlot = ({ thing }: { readonly thing: ThingId }) => <SideNavigation.Item ref={useRailSlotRef(thing)} />;

const isSession = (page: ReturnType<typeof usePageView>) =>
	"path" in page && page.path.at(-1)?.kind === SessionWorkspace.name;

function Dot() {
	const { t } = useMessages(messages);
	return (
		<span aria-label={t("needsYou")} className={css.dot} role="img">
			●
		</span>
	);
}

type SectionRowProps = {
	readonly thing: ThingId;
	readonly section: Exclude<Section, "code" | "commits">;
	readonly count: string;
	readonly needsYou?: boolean;
};

/** A section of the review on screen. */
function SectionRow({ thing, section, count, needsYou = false }: SectionRowProps) {
	const { t } = useMessages(messages);
	const now = useSection(thing);
	return (
		<SideNavigation.Item className={css.row}>
			<button
				aria-current={now === section ? "true" : undefined}
				className={css.section}
				onClick={() => showSection(thing, section)}
				type="button"
			>
				<span className={css.name}>{t(`row_${section}`)}</span>
				<span className={css.end} data-needs-you={needsYou ? "" : undefined}>
					{count}
				</span>
			</button>
		</SideNavigation.Item>
	);
}
