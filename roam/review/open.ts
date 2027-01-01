import { useAction, useHeld, useLinks } from "@earendil-works/pi-roam/v1/web";
import type { ReviewTarget } from "../trail/review-messages.ts";
import { MyReviews } from "./contract.ts";

const NOTHING = [] as const;

/** Opens the person's review of something, made when they have none; `undefined` while that can't be asked. */
export function useOpenReview() {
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
