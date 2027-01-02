import { existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { pluginFile } from "@earendil-works/chord/plugins";
import { arr, bool, int, obj, opt, type Static, str } from "@earendil-works/pi-roam/v1";
import { type ConfigState, defineConfigFile } from "@earendil-works/pi-roam/v1/server";
import { trailPlugin } from "./plugin.ts";
import type { Program } from "./running.ts";

/** Who reports a generation of the file as read: `pi-roam config check` waits for it. */
export const SETTINGS_REPORTER = trailPlugin.id("settings");

const Settings = obj({
	trail: opt(str({ min: 1 })),
	hosts: opt(arr(str({ pattern: "^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$" }))),
	maxLanguageServers: opt(int({ min: 1, max: 64 })),
	/** Whether the machine's owner has the settings, inbox and sign-in of the `trail` in their terminal. */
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

export const isOnePerson = ({ onePerson }: Settings): boolean => onePerson ?? true;

/**
 * The trail to run: from the source this plugin was installed with, which is the only one sure to match it. A copy of
 * the plugin without that source has the settings' trail, else the one on the PATH.
 */
function trailOf({ trail = "trail" }: Settings): Program {
	const source = dirname(dirname(dirname(pluginFile("plugin.json"))));
	if (!existsSync(join(source, "cmd", "trail"))) return { command: trail, args: [] };
	return { command: "go", args: ["-C", source, "run", "./cmd/trail"] };
}

export function programOf(settings: Settings): Program {
	const { command, args } = trailOf(settings);
	const { maxLanguageServers } = settings;
	return {
		command,
		args: [
			...args,
			"sessions",
			"-hosts",
			hostsOf(settings).join(","),
			...(maxLanguageServers === undefined ? [] : ["-max-language-servers", String(maxLanguageServers)]),
			...(isOnePerson(settings) ? ["-own"] : []),
		],
	};
}
