import { defineFacet, Translations } from "@earendil-works/pi-roam/v1";
import { CodeIcon, thingPage, workspacePage } from "@earendil-works/pi-roam/v1/web";
import { ReviewKind, ReviewView, Shelf } from "./contract.ts";
import { messages } from "./messages.ts";
import { ReviewPage } from "./page.tsx";

export default defineFacet((_host, self) => {
	workspacePage(self, Shelf, { title: messages.message("shelf"), icon: CodeIcon });
	thingPage(self, ReviewKind, {
		title: messages.message("review"),
		icon: CodeIcon,
		views: [
			{ id: ReviewView, title: messages.message("review"), area: "main", component: ReviewPage, read: ["target"] },
		],
	});
	self.contribute(Translations, messages.translations);
});
