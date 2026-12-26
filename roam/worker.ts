import { defineFacet } from "@earendil-works/pi-roam/v1";
import { switchedTools, switchesTools } from "@earendil-works/pi-roam/v1/worker/harness";
import { TOOLS_DESCRIPTION, TOOLS_INSTRUCTIONS, trailTools } from "./agent-tools.ts";
import { TOOL_SWITCHES, TrailTools } from "./own.ts";

export default defineFacet((_host, self) => {
	switchedTools(self, TrailTools, trailTools());
	switchesTools(self, TrailTools, {
		description: TOOLS_DESCRIPTION,
		instructions: TOOLS_INSTRUCTIONS,
		names: TOOL_SWITCHES,
		seed: "Trail",
	});
});
