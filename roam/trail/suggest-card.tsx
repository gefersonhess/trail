import { useAction, useHeld, useMessages } from "@earendil-works/pi-roam/v1/web";
import { type ItemCall, type ToolCard, useSessionSide } from "@earendil-works/pi-roam/v1/web/transcript";
import { useOpenReview } from "../review/open.ts";
import { SessionReviewSide } from "../review/side.web.ts";
import { messages } from "./messages.ts";
import { MyTrail } from "./own.ts";
import { type Shown, type Suggestion, useShown } from "./suggestions.ts";
import css from "./trail.module.css";

const NOTHING = [] as const;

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

/** The comments of one `suggest`, each with what the reviewer did with it while the review is open beside the chat. */
export function SuggestItem({ call }: { readonly call: Pick<ItemCall, "args" | "session"> }) {
	const { t } = useMessages(messages);
	const trail = useShown(call.session);
	const side = useSessionSide();
	const openReview = useOpenReview();
	const mine = useHeld(MyTrail, {}, NOTHING);
	const held = mine.kind === "ready" ? mine.held : undefined;
	const action = useAction(held);
	const open = () =>
		void action.run(async (ctx) => {
			const { pull } = await held!.plain.pullOf({ session: call.session }, ctx);
			if (pull === null) side!.open(SessionReviewSide);
			else openReview!({ pull }, `#${pull.number} ${pull.repo}`);
		});
	return (
		<div className={css.suggest}>
			{commentsOf(call).map(({ text, where }) => {
				const now = trail?.suggestions.find((suggestion) => suggestion.text === text);
				return (
					<div className={css.suggestion} data-state={now?.state} key={`${where} ${text}`}>
						<p>
							<span className={css.about}>{where}</span> {text}
						</p>
						{now === undefined ? null : <Answers now={now} answer={trail!.answer} />}
					</div>
				);
			})}
			{trail === undefined && side !== undefined && openReview !== undefined && held !== undefined ? (
				<button onClick={open} type="button">
					{t("openToAnswer")}
				</button>
			) : null}
		</div>
	);
}

function Answers({ now, answer }: { readonly now: Suggestion } & Pick<Shown, "answer">) {
	const { t } = useMessages(messages);
	if (now.state !== "open") return <span className={css.about}>{t(now.state)}</span>;
	return (
		<span className={css.answers}>
			{(["keep", "edit", "discard"] as const).map((act) => (
				<button key={act} onClick={() => answer(now.id, act)} type="button">
					{t(act)}
				</button>
			))}
		</span>
	);
}
