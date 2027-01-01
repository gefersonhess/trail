import { agentTool, defineFacet, Translations } from "@earendil-works/pi-roam/v1";
import { appView, CheckRow, CodeIcon, homePath, requestForm, useMessages } from "@earendil-works/pi-roam/v1/web";
import { switchesPage } from "@earendil-works/pi-roam/v1/web/harness";
import { type HomeTileProps, homePart, type PixelGlyph } from "@earendil-works/pi-roam/v1/web/home";
import { preferenceSection } from "@earendil-works/pi-roam/v1/web/preferences";
import { ShareParts } from "@earendil-works/pi-roam/v1/web/things";
import { entryRenderer, SessionParts, sidePart, toolCard } from "@earendil-works/pi-roam/v1/web/transcript";
import { useLayoutEffect } from "react";
import { messages } from "./messages.ts";
import { Discussed, ReviewsWaiting, TOOL_SWITCHES, TrailApp, TrailTools } from "./own.ts";
import { TrailPane } from "./own.web.ts";
import { trailPlugin } from "./plugin.ts";
import { TrailPreferences } from "./preferences.tsx";
import { SUGGEST_CARD } from "./suggest-card.tsx";
import { DiscussedBody, SharedCodeNote, TrailAppView, TrailPaneView } from "./trail-app.tsx";
import { WaitingCount, WaitingForm } from "./waiting.tsx";

export default defineFacet((_host, self) => {
	appView(self, {
		id: TrailApp,
		title: messages.message("app"),
		icon: CodeIcon,
		component: TrailAppView,
	});
	homePart(self, { slot: "tile", part: trailPlugin.id("tile"), component: TrailTile });
	preferenceSection(self, {
		name: "trail",
		title: messages.message("tokensTitle"),
		icon: CodeIcon,
		component: TrailPreferences,
	});
	self.contribute(SessionParts, [
		sidePart({ token: TrailPane, title: messages.message("app"), icon: CodeIcon, component: TrailPaneView }),
	]);
	self.contribute(ShareParts, [
		{ slot: "share", part: trailPlugin.id("shared-code"), order: 20, component: SharedCodeNote },
		{ slot: "invite", part: trailPlugin.id("invited-to-code"), order: 20, component: SharedCodeNote },
	]);
	requestForm(self, ReviewsWaiting, WaitingForm, {
		icon: CodeIcon,
		title: messages.message("waitingTitle"),
		description: WaitingCount,
	});
	entryRenderer(self, Discussed, DiscussedBody);
	toolCard(self, agentTool(TrailTools.name, "suggest"), SUGGEST_CARD);
	switchesPage(self, TrailTools, {
		makeRow: CheckRow,
		title: messages.message("toolsTitle"),
		icon: CodeIcon,
		switches: TOOL_SWITCHES,
		note: messages.message("toolsNote"),
		hiddenLine: messages.message("toolsHidden"),
		labels: {
			read: { label: messages.message("toolRead") },
			diff: { label: messages.message("toolDiff") },
			suggest: { label: messages.message("toolSuggest") },
		},
	});
	self.contribute(Translations, messages.translations);
});

const PATH_THROUGH_CODE: PixelGlyph = {
	columns: 5,
	cells: [
		[0, 0, "cyan"],
		[1, 0, "cyan"],
		[1, 1, "cyan"],
		[1, 2, "cyan"],
		[2, 2, "yellow"],
		[3, 2, "yellow"],
		[3, 3, "yellow"],
		[3, 4, "coral"],
		[4, 4, "coral"],
	],
};

function TrailTile({ onTile }: HomeTileProps) {
	const { t } = useMessages(messages);
	const title = t("app");
	useLayoutEffect(() => {
		onTile({ title, glyph: PATH_THROUGH_CODE, path: homePath([], TrailApp) });
	}, [onTile, title]);
	return null;
}
