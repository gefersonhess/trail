import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { useKept } from "./kept.ts";
import type { Command } from "./keys.ts";
import { messages } from "./messages.ts";
import css from "./review.module.css";

/** Where the call path is while reviewing. */
export type Place = "left" | "top" | "bottom" | "sidebar";
type Choice = { readonly at: Place; readonly hidden: boolean };

/** The place of the path, which each layout remembers by itself. */
export function usePathPlace(split: boolean) {
	const unified = useKept<Choice>("path.unified", { at: "left", hidden: false });
	const sideBySide = useKept<Choice>("path.split", { at: "top", hidden: false });
	const [choice, choose] = split ? sideBySide : unified;
	return {
		...choice,
		put: (at: Place) => choose({ at, hidden: false }),
		hide: () => choose({ ...choice, hidden: !choice.hidden }),
	};
}

export const PLACES = { pathLeft: "left", pathTop: "top", pathBottom: "bottom", pathSidebar: "sidebar" } as const;

const ROWS = [
	["pathLeft", "h"],
	["pathTop", "k"],
	["pathBottom", "j"],
	["pathSidebar", "s"],
	["pathHide", "\\"],
] as const satisfies readonly (readonly [Command, string])[];

export type PathMenuProps = {
	readonly at: Place;
	readonly hidden: boolean;
	readonly split: boolean;
	readonly onRun: (command: Command) => void;
};

/** The places the path can be in, each with the key that picks it. */
export function PathMenu({ at, hidden, split, onRun }: PathMenuProps) {
	const { t } = useMessages(messages);
	return (
		<div aria-label={t("pathPlace")} className={css.menu} role="menu">
			<strong>{t(split ? "pathInSplit" : "pathInUnified")}</strong>
			{ROWS.map(([command, key]) => {
				const chosen = command === "pathHide" ? hidden : !hidden && PLACES[command] === at;
				return (
					<button
						aria-checked={chosen}
						data-place={command}
						key={command}
						onClick={() => onRun(command)}
						role="menuitemradio"
						tabIndex={-1}
						type="button"
					>
						<i aria-hidden />
						<span>{t(command)}</span>
						{chosen ? <span>✓</span> : null}
						<kbd>{key}</kbd>
					</button>
				);
			})}
			<p>{t(split ? "pathHintSplit" : "pathHintUnified")}</p>
		</div>
	);
}
