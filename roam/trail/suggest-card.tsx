import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { type ItemCall, type ToolCard, useSessionSide } from "@earendil-works/pi-roam/v1/web/transcript";
import { messages } from "./messages.ts";
import { TrailPane } from "./own.web.ts";
import type { Suggestion } from "./screen-messages.ts";
import { useShown } from "./suggestions.ts";
import css from "./trail.module.css";

type Comment = { readonly text: string; readonly where: string };

/** Agents write the arguments, and a long script's are cut: only what reads as a comment counts. */
function commentsOf({ args }: Pick<ItemCall, "args">): readonly Comment[] {
	if (args.kind !== "object" || !Array.isArray(args.value.comments)) return [];
	return args.value.comments.flatMap((comment) => {
		if (typeof comment !== "object" || comment === null || Array.isArray(comment)) return [];
		const { text, path, line } = comment;
		if (typeof text !== "string") return [];
		return [
			{ text: text.trim(), where: typeof path === "string" ? `${path}${line === undefined ? "" : `:${line}`}` : "" },
		];
	});
}

const said = (key: "suggested" | "suggesting") => (call: Pick<ItemCall, "args">) =>
	({ kind: "agent", verb: messages.message(key, commentsOf(call).length) }) as const;

export const SUGGEST_CARD: ToolCard = {
	describe: said("suggested"),
	running: said("suggesting"),
	standalone: true,
	item: SuggestItem,
};

/** The comments of one `suggest`, each with what the reviewer did with it while Trail is open beside the chat. */
export function SuggestItem({ call }: { readonly call: Pick<ItemCall, "args" | "session"> }) {
	const { t } = useMessages(messages);
	const trail = useShown(call.session);
	const side = useSessionSide();
	return (
		<div className={css.suggest}>
			{commentsOf(call).map(({ text, where }) => {
				const now = trail?.suggestions.find((suggestion) => suggestion.text === text);
				return (
					<div className={css.suggestion} data-state={now?.state} key={`${where} ${text}`}>
						<p>
							<span className={css.about}>{where}</span> {text}
						</p>
						{now === undefined ? null : <Answers now={now} send={trail!.send} />}
					</div>
				);
			})}
			{trail === undefined && side !== undefined ? (
				<button onClick={() => side.open(TrailPane)} type="button">
					{t("openToAnswer")}
				</button>
			) : null}
		</div>
	);
}

type AnswersProps = { readonly now: Suggestion; readonly send: NonNullable<ReturnType<typeof useShown>>["send"] };

function Answers({ now, send }: AnswersProps) {
	const { t } = useMessages(messages);
	if (now.state !== "open") return <span className={css.about}>{t(now.state)}</span>;
	return (
		<span className={css.answers}>
			{(["keep", "edit", "discard"] as const).map((act) => (
				<button key={act} onClick={() => send({ finding: { id: now.id, do: act } })} type="button">
					{t(act)}
				</button>
			))}
		</span>
	);
}
