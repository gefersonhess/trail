import { Discussed } from "../trail/own.ts";

/** What an entry of a conversation has, as far as an answer is read from it. */
export type Entry = {
	readonly kind: string;
	readonly data?: unknown;
	readonly model?: readonly { readonly role: string; readonly content?: unknown; readonly stopReason?: string }[];
};
export type Answer = { readonly answer: string } | { readonly failed: true };

const textOf = (content: unknown): string =>
	Array.isArray(content)
		? content
				.flatMap((part: { readonly type?: string; readonly text?: string }) =>
					part.type === "text" && part.text !== undefined ? [part.text] : [],
				)
				.join("\n\n")
				.trim()
		: "";

const isAsk = ({ kind, data }: Entry, ask: string) =>
	kind === Discussed.kind &&
	// Pi Roam keeps what an entry draws beside who said it.
	(data as { readonly drawn?: { readonly ask?: string } } | undefined)?.drawn?.ask === ask;

/** The agent's answer to a question of the review, from its chat's newest entries; undefined while it is on it. */
export function answerTo(entries: readonly Entry[], ask: string, isRunning: boolean): Answer | undefined {
	const at = entries.findIndex((entry) => isAsk(entry, ask));
	if (at < 0) return isRunning || entries.length === 0 ? undefined : { failed: true };
	let isStopped = false;
	for (const { model = [] } of entries.slice(at + 1)) {
		for (const { role, content, stopReason } of model) {
			if (role === "user" && isStopped) return { failed: true };
			if (role !== "assistant") continue;
			if (stopReason === "stop" || stopReason === "length") return { answer: textOf(content) };
			isStopped = stopReason === "error" || stopReason === "aborted";
		}
	}
	return isStopped && !isRunning ? { failed: true } : undefined;
}
