import {
	type Held,
	PickRow,
	RowHeading,
	RowList,
	RowNote,
	SwitchRow,
	useHeld,
	useMessages,
	ValueRow,
} from "@earendil-works/pi-roam/v1/web";
import { useState, useSyncExternalStore } from "react";
import css from "./list.module.css";
import { useListClient } from "./list.tsx";
import { messages } from "./messages.ts";
import { MyTrail } from "./own.ts";
import type { Layout, Settings } from "./review-messages.ts";
import { TokenForm } from "./token-form.tsx";

const HOSTS = ["hosts", "terminal"] as const;
const LEFT_OUT = [
	["titles", "titlesNote"],
	["labels", undefined],
	["authors", undefined],
	["files", "filesNote"],
] as const satisfies readonly (readonly [keyof Settings, string | undefined])[];

/** The person's section of Trail under Your preferences. */
export function TrailPreferences() {
	const { t } = useMessages(messages);
	const hold = useHeld(MyTrail, {}, HOSTS);
	if (hold.kind === "loading") return null;
	if (hold.kind !== "ready") return <p>{t("peopleOnly")}</p>;
	const { hosts, terminal } = hold.held.data;
	return (
		<>
			<OwnSettings mine={hold.held} />
			<RowHeading>{t("githubTokens")}</RowHeading>
			{terminal ? <RowNote>{t("terminalSignIn")}</RowNote> : <TokenForm hosts={hosts} mine={hold.held} />}
			<RowNote>{t("preferencesNote")}</RowNote>
		</>
	);
}

function OwnSettings({ mine }: { readonly mine: Held<typeof MyTrail> }) {
	const { t } = useMessages(messages);
	const client = useListClient(mine, "settings");
	const { settings, error } = useSyncExternalStore(client.subscribe, client.known);
	const [failed, setFailed] = useState<string>();
	const set = (change: Partial<Settings>) => {
		setFailed(undefined);
		client.ask("settings", change).catch((problem: Error) => setFailed(problem.message));
	};
	const problem = failed ?? error;
	const said = problem === undefined ? null : <p role="alert">{problem}</p>;
	if (settings === undefined) return said;
	return (
		<>
			{said}
			<RowHeading>{t("readingDiff")}</RowHeading>
			<RowList>
				<PickRow<Layout>
					description={t("layoutNote")}
					label={t("layout")}
					onPick={(layout) => set({ layout })}
					options={[
						{ value: "unified", label: t("unified") },
						{ value: "side-by-side", label: t("sideBySide") },
					]}
					value={settings.layout}
				/>
				<SwitchRow
					checked={settings.tint}
					description={t("tintNote")}
					label={t("tint")}
					onChange={(tint) => set({ tint })}
				/>
				<SwitchRow
					checked={settings.seenOnScroll}
					description={t("seenOnScrollNote")}
					label={t("seenOnScroll")}
					onChange={(seenOnScroll) => set({ seenOnScroll })}
				/>
			</RowList>
			<RowHeading>{t("leftOut")}</RowHeading>
			<RowList>
				{LEFT_OUT.map(([name, note]) => (
					<TextSetting
						description={note === undefined ? t("leftOutNote") : `${t(note)} ${t("leftOutNote")}`}
						key={name}
						label={t(name)}
						onSave={(text) => set({ [name]: text.split("\n") })}
						text={settings[name].join("\n")}
						value={t("rules", settings[name].length)}
					/>
				))}
			</RowList>
			<RowHeading>{t("theAgent")}</RowHeading>
			<RowList>
				<TextSetting
					description={t("instructionsNote")}
					label={t("instructions")}
					onSave={(instructions) => set({ instructions })}
					text={settings.instructions}
					value={t(settings.instructions === "" ? "ownText" : "yourText")}
				/>
			</RowList>
		</>
	);
}

type TextSettingProps = {
	readonly label: string;
	readonly description: string;
	readonly value: string;
	readonly text: string;
	readonly onSave: (text: string) => void;
};

/** A row that opens a box to write its text in. */
function TextSetting({ label, description, value, text, onSave }: TextSettingProps) {
	const { t } = useMessages(messages);
	const [now, setNow] = useState<string>();
	return (
		<>
			<ValueRow
				description={description}
				label={label}
				onChoose={() => setNow(now === undefined ? text : undefined)}
				value={value}
			/>
			{now === undefined ? null : (
				<form
					className={css.write}
					onSubmit={(event) => {
						event.preventDefault();
						onSave(now);
						setNow(undefined);
					}}
				>
					<textarea
						aria-label={label}
						onChange={(event) => setNow(event.target.value)}
						rows={Math.min(Math.max(now.split("\n").length + 1, 3), 12)}
						value={now}
					/>
					<button type="submit">{t("save")}</button>
				</form>
			)}
		</>
	);
}
