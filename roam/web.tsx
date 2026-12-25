import { defineFacet, Translations } from "@earendil-works/pi-roam/v1";
import { appView, CodeIcon, homePath, useMessages } from "@earendil-works/pi-roam/v1/web";
import { type HomeTileProps, homePart, type PixelGlyph } from "@earendil-works/pi-roam/v1/web/home";
import { preferenceSection } from "@earendil-works/pi-roam/v1/web/preferences";
import { useLayoutEffect } from "react";
import { messages } from "./messages.ts";
import { TrailApp } from "./own.ts";
import { trailPlugin } from "./plugin.ts";
import { TokensSection, TrailAppView } from "./trail-app.tsx";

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
		component: TokensSection,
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
