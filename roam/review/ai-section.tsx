import { Markdown } from "@earendil-works/elanor-markdown/react";
import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { useImperativeHandle, useState, useSyncExternalStore } from "react";
import type { Ai, Asked, Finding } from "../trail/review-messages.ts";
import { Blocked, Private, Quick, Suggested, useAsking } from "./agent.tsx";
import type { ReviewClient } from "./client.ts";
import { messages } from "./messages.ts";
import css from "./review.module.css";
import { firstWords, List, On, type SectionProps, usePicked } from "./section.tsx";
import { TextBox } from "./text-box.tsx";
import { atLine, type Listed, placeName } from "./writing.ts";

const WHOLE = "whole";
type Item = { readonly id: string; readonly finding?: Finding; readonly asked?: Asked };

function groupsOf(ai: Ai | undefined): readonly Listed<Item>[] {
	const found = (state: Finding["state"]) =>
		ai?.findings.filter((one) => one.state === state).map((finding): Item => ({ id: finding.id, finding })) ?? [];
	return [
		{ group: "wholeChange", items: [{ id: WHOLE }] },
		{ group: "suggestedByAgent", items: found(undefined) },
		{
			group: "youAsked",
			items:
				ai?.asked
					.filter(({ kind }) => kind === undefined || kind === "fix" || kind === "comments")
					.map((asked): Item => ({ id: asked.id, asked }))
					.reverse() ?? [],
		},
		{ group: "kept", items: found("kept") },
		{ group: "dismissed", items: found("dismissed") },
	].filter(({ items }) => items.length > 0);
}

/** What the agent said of the review: its overview, what it suggests, and what the person asked. */
export function AiSection({ client, outline, onKeys, onShow, onNew, onChat, onEdit, ref }: SectionProps) {
	const { t } = useMessages(messages);
	const { ai } = useSyncExternalStore(client.subscribe, client.known);
	const { picked, pick, move } = usePicked<Item>(groupsOf(ai));
	const { finding, asked } = picked ?? {};
	const on = finding ?? (asked?.path === undefined ? undefined : { ...asked, path: asked.path });
	useImperativeHandle(ref, () => ({
		run: (command) => {
			if (move(command)) return true;
			if (command === "drop" && finding !== undefined && finding.state === undefined)
				void client.ask("finding", { id: finding.id, state: "dismissed" }).catch(() => {});
			else if (command === "edit" && finding !== undefined) onEdit(finding);
			else if (command === "open" && on !== undefined) {
				const spot = atLine(outline, on);
				if (spot !== undefined) onShow(spot);
			} else return false;
			return true;
		},
	}));
	if (ai === undefined) return null;
	return (
		<div className={css.section}>
			<List
				groups={groupsOf(ai)}
				newLabel={t("newButton")}
				none=""
				onNew={onNew}
				onPick={pick}
				picked={picked?.id}
				row={({ finding, asked }) => {
					if (finding !== undefined) {
						const end = (
							<span className={css.size} data-kind={finding.kind}>
								{t(finding.kind)}
							</span>
						);
						return { name: placeName(outline, finding), end, text: firstWords(finding.text) };
					}
					if (asked === undefined)
						return {
							name: t("agentReview"),
							end: null,
							text: firstWords(ai.overview ?? lastReview(ai)?.answer ?? t("noOverview")),
						};
					return {
						name:
							asked.path === undefined ? t("wholeChange") : placeName(outline, { ...asked, path: asked.path }),
						end: asked.answer === undefined && asked.failed !== true ? <span className={css.size}>…</span> : null,
						text: firstWords(asked.question),
					};
				}}
				title={t("ai")}
			/>
			<div className={css.detail}>
				{on === undefined ? null : (
					<On client={client} lines={on} onShow={onShow} outline={outline}>
						{null}
					</On>
				)}
				{finding !== undefined ? (
					<Suggested client={client} finding={finding} key={finding.id} onEdit={onEdit} />
				) : asked !== undefined ? (
					<Quick asked={asked} client={client} key={asked.id} onChat={onChat} title={t("youAndAgent")} />
				) : (
					<AgentReview ai={ai} client={client} onChat={onChat} onKeys={onKeys} />
				)}
			</div>
		</div>
	);
}

const lastReview = (ai: Ai) => ai.asked.findLast(({ kind }) => kind === "review");

/** Whether the agent is on something of a kind the person asked for. */
export const isOn = (ai: Ai | undefined, kind: Asked["kind"]): boolean =>
	ai?.asked.some((one) => one.kind === kind && one.answer === undefined && one.failed !== true) ?? false;

type AgentReviewProps = {
	readonly client: ReviewClient;
	readonly ai: Ai;
	readonly onChat: () => void;
	readonly onKeys: () => void;
};

/** The agent's review of the whole change, which never starts by itself. */
function AgentReview({ client, ai, onChat, onKeys }: AgentReviewProps) {
	const { t } = useMessages(messages);
	const { ask, busy, notice } = useAsking(client);
	const { instructions = "" } = useSyncExternalStore(client.subscribe, client.known).settings ?? {};
	const [text, setText] = useState(instructions);
	const isReviewing = isOn(ai, "review");
	const last = lastReview(ai);
	const keep = () => (text === instructions ? undefined : client.change({ instructions: text }));
	const start = async () => {
		await keep();
		ask({ kind: "review" });
	};
	return (
		<>
			{ai.overview === undefined ? null : <AgentOverview ai={ai} />}
			{ai.overview === undefined && last?.answer !== undefined ? (
				<Private title={t("agentReview")}>
					<Markdown text={last.answer} />
				</Private>
			) : null}
			<p className={css.quiet}>{t("agentReviewAbout")}</p>
			<div className={css.composer}>
				<p className={css.quiet}>{t("instructions")}</p>
				<TextBox
					label={t("instructions")}
					onClose={() => {
						void keep()?.catch(() => {});
						onKeys();
					}}
					onText={setText}
					placeholder={t("instructionsEmpty")}
					text={text}
				/>
			</div>
			<Blocked ai={ai} client={client} />
			<div className={css.buttons}>
				<button
					data-main=""
					disabled={busy || isReviewing || ai.blocked !== undefined}
					onClick={() => void start().catch(() => {})}
					type="button"
				>
					{t(last === undefined ? "runReview" : "runAgain")}
				</button>
				{isReviewing ? <output>{t("reviewing")}</output> : null}
				{last?.failed === true ? <span className={css.problem}>{t("noAnswer")}</span> : null}
				{last === undefined ? null : (
					<button onClick={onChat} type="button">
						{t("openChat")}
					</button>
				)}
			</div>
			{notice}
		</>
	);
}

/** The agent's words on the whole change. */
export function AgentOverview({ ai }: { readonly ai: Ai }) {
	const { t } = useMessages(messages);
	return (
		<Private title={t("agentOverview")}>
			{ai.older === true ? <p className={css.problem}>{t("olderOverview")}</p> : null}
			<Markdown text={ai.overview ?? ""} />
		</Private>
	);
}
