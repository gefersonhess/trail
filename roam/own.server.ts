import { arr, bool, int, obj, opt, type Static, str } from "@earendil-works/pi-roam/v1";
import { type ConfigState, defineConfigFile } from "@earendil-works/pi-roam/v1/server";
import { trailPlugin } from "./plugin.ts";
import type { Program } from "./screens.ts";

/** Who reports a generation of the file as read: `pi-roam config check` waits for it. */
export const SETTINGS_REPORTER = trailPlugin.id("settings");

const Settings = obj({
	trail: opt(str({ min: 1 })),
	hosts: opt(arr(str({ pattern: "^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$" }))),
	maxLanguageServers: opt(int({ min: 1, max: 64 })),
	/** The machine's owner has the settings, inbox and sign-in of the `trail` in their terminal. */
	onePerson: opt(bool()),
});
type Settings = Static<typeof Settings>;

/** `gefersonhess.trail.json`: what whoever runs this Pi decides for everyone. */
export const TrailFile = defineConfigFile({
	name: "gefersonhess.trail.json",
	format: "jsonc",
	schema: Settings,
	display: { "/": "value" },
	reporters: [SETTINGS_REPORTER],
});

/** The settings in effect: the Pi's file over the device policy's, each as last read well. */
export function settingsOf(state: ConfigState<Settings, Settings>): Settings {
	const [admin, pi] = [state.layers.admin, state.layers.pi].map((layer) => {
		if (layer.kind === "read") return layer.value;
		return layer.kind === "unreadable" ? (layer.held?.value ?? {}) : {};
	});
	return { ...admin, ...pi };
}

export const hostsOf = ({ hosts }: Settings): readonly string[] => hosts ?? ["github.com"];

export function programOf(settings: Settings): Program {
	const { trail = "trail", maxLanguageServers, onePerson } = settings;
	return {
		command: trail,
		args: [
			"-hosts",
			hostsOf(settings).join(","),
			...(maxLanguageServers === undefined ? [] : ["-max-language-servers", String(maxLanguageServers)]),
			...(onePerson === true ? ["-own"] : []),
		],
	};
}
