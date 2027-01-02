import { defineFacet, Translations } from "@earendil-works/pi-roam/v1";
import { CodeIcon, command, thingPage, workspacePage } from "@earendil-works/pi-roam/v1/web";
import { CodingRailSections } from "@earendil-works/pi-roam/v1/web/coding";
import { SessionParts, sidePart } from "@earendil-works/pi-roam/v1/web/transcript";
import { TrailAppView } from "../trail/trail-app.tsx";
import { PullsView, ReviewKind, ReviewView, Shelf } from "./contract.ts";
import { messages } from "./messages.ts";
import { ReviewPage, SessionReview } from "./page.tsx";
import { reviewPlugin } from "./plugin.ts";
import { TrailSection } from "./rail.tsx";
import { SessionReviewSide } from "./side.web.ts";
import { ReviewPull, ReviewSession } from "./start.tsx";

export default defineFacet((_host, self) => {
	workspacePage(self, Shelf, {
		title: messages.message("shelf"),
		icon: CodeIcon,
		views: [{ id: PullsView, title: messages.message("pulls"), component: TrailAppView }],
	});
	thingPage(self, ReviewKind, {
		title: messages.message("review"),
		icon: CodeIcon,
		views: [
			{ id: ReviewView, title: messages.message("review"), area: "main", component: ReviewPage, read: ["target"] },
		],
	});
	command(self, ReviewPull);
	command(self, ReviewSession);
	self.contribute(CodingRailSections, [
		{ slot: "body", part: reviewPlugin.id("rail"), order: 5, component: TrailSection },
	]);
	self.contribute(SessionParts, [
		sidePart({
			token: SessionReviewSide,
			title: messages.message("itsChanges"),
			icon: CodeIcon,
			component: SessionReview,
		}),
	]);
	self.contribute(Translations, messages.translations);
});
