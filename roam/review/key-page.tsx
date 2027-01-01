import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { KEYS } from "./keys.ts";
import { messages } from "./messages.ts";
import css from "./review.module.css";

const GROUPS = {
	move: "groupMove",
	window: "groupWindow",
	cursor: "groupCursor",
	view: "groupView",
	line: "groupLine",
	write: "groupWrite",
} as const;

/** Every key of the review. */
export function KeyPage({ onClose }: { readonly onClose: () => void }) {
	const { t } = useMessages(messages);
	return (
		<section aria-label={t("keysTitle")} className={css.keyPage}>
			<header>
				<strong>{t("keysTitle")}</strong>
				<button onClick={onClose} type="button">
					<kbd>esc</kbd> {t("close")}
				</button>
			</header>
			<div>
				{(Object.keys(GROUPS) as (keyof typeof GROUPS)[]).map((group) => (
					<dl key={group}>
						<h3>{t(GROUPS[group])}</h3>
						{Object.values(KEYS)
							.filter((one) => one.group === group)
							.map(({ keys, about }) => (
								<div key={about}>
									<dt>
										{keys.map((key) => (
											<kbd key={key}>{key}</kbd>
										))}
									</dt>
									<dd>{about}</dd>
								</div>
							))}
					</dl>
				))}
			</div>
		</section>
	);
}
