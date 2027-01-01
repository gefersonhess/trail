import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { messages } from "./messages.ts";
import type { KeyTable } from "./press.ts";
import css from "./review.module.css";

type KeyPageProps = {
	readonly keys: KeyTable;
	/** What each group of them is called, in order. */
	readonly groups: Readonly<Record<string, string>>;
	readonly onClose: () => void;
};

/** Every key of a page. */
export function KeyPage({ keys, groups, onClose }: KeyPageProps) {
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
				{Object.entries(groups).map(([group, title]) => (
					<dl key={group}>
						<h3>{title}</h3>
						{Object.values(keys)
							.filter((one) => one.group === group)
							.map(({ keys: each, about }) => (
								<div key={about}>
									<dt>
										{each.map((key) => (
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
