import type { SessionId } from "@earendil-works/pi-roam/v1";
import {
	CodeIcon,
	type Command,
	useAction,
	useCommand,
	useHeld,
	useLinks,
	useMessages,
} from "@earendil-works/pi-roam/v1/web";
import { CommandGroup, CommandItem, useCommandMenuQuery } from "@earendil-works/pi-roam/v1/web/commands";
import { MyTrail } from "../trail/own.ts";
import type { ReviewTarget } from "../trail/review-messages.ts";
import { MyReviews } from "./contract.ts";
import { messages } from "./messages.ts";
import { reviewPlugin } from "./plugin.ts";
import { pullIn } from "./pull-in.ts";
import css from "./start.module.css";

const KNOWN = ["hosts", "waiting"] as const;
const NOTHING = [] as const;

export const ReviewPull: Command = {
	id: reviewPlugin.id("review-pull"),
	title: messages.message("reviewPull"),
	icon: CodeIcon,
};
export const ReviewSession: Command = {
	id: reviewPlugin.id("review-session"),
	title: messages.message("reviewSession"),
	icon: CodeIcon,
};

/** Opens the person's review of something, made when they have none; `undefined` while that can't be asked. */
function useOpenReview() {
	const mine = useHeld(MyReviews, {}, NOTHING);
	const links = useLinks();
	const held = mine.kind === "ready" ? mine.held : undefined;
	const action = useAction(held);
	const open = (target: ReviewTarget, name: string) =>
		void action.run(async (ctx) => {
			const place = await held!.plain.open({ target, name }, ctx);
			links.open({ kind: "thing", ...place });
		});
	return held === undefined ? undefined : open;
}

/** ⌘K's Review a pull request: what needs the person, and whatever they paste. */
export function ReviewPullCommand() {
	const open = useOpenReview();
	useCommand(ReviewPull, open === undefined ? undefined : () => ({ page: <PullPage open={open} /> }));
	return null;
}

function PullPage({ open }: { readonly open: (target: ReviewTarget, name: string) => void }) {
	const { t } = useMessages(messages);
	const query = useCommandMenuQuery();
	const trail = useHeld(MyTrail, {}, KNOWN);
	if (trail.kind !== "ready") return null;
	const { hosts, waiting } = trail.held.data;
	const pasted = pullIn(
		query,
		hosts.map(({ host }) => host),
	);
	const words = query.toLowerCase().split(/\s+/);
	const found = waiting.first.filter(({ name, title }) =>
		words.every((word) => `${name} ${title}`.toLowerCase().includes(word)),
	);
	return (
		<>
			{pasted === undefined ? null : (
				<CommandGroup title={messages.message("pasted")}>
					<CommandItem
						icon={CodeIcon}
						onPick={() => open({ pull: pasted }, `#${pasted.number} ${pasted.repo}`)}
						title={`${pasted.repo}#${pasted.number}`}
					/>
				</CommandGroup>
			)}
			{pasted !== undefined || found.length === 0 ? null : (
				<CommandGroup title={messages.message("needsYou")}>
					{found.map(({ name, title, reason, pull }) =>
						pull === undefined ? null : (
							<CommandItem
								hint={`${name}, ${reason}`}
								icon={CodeIcon}
								key={name}
								onPick={() => open({ pull }, `#${pull.number} ${title}`)}
								title={title}
							/>
						),
					)}
				</CommandGroup>
			)}
			{pasted === undefined ? <p className={css.hint}>{t("pasteLink")}</p> : null}
		</>
	);
}

/** ⌘K's Review this session's changes, while a session shows. */
export function ReviewSessionCommand({ session }: { readonly session: SessionId }) {
	const { t } = useMessages(messages);
	const open = useOpenReview();
	useCommand(ReviewSession, open === undefined ? undefined : () => open({ session }, t("sessionChanges")));
	return null;
}
