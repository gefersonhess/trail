import type { About, CodeLine, Kind } from "../trail/review-messages.ts";
import type { ReviewClient } from "./client.ts";
import { Composer, Mine, Talk } from "./talk.tsx";
import { type Lines, lastOf, saidAt } from "./writing.ts";

/** What is open under a line of the code: what is said on it, or a box to write in. */
export type Open = {
	readonly lines: Lines;
	/** A new comment, with the text of its last line, which it follows. */
	readonly writing?: { readonly kind: Kind; readonly text: string; readonly focus: boolean };
	/** The thread whose reply is being written, and the comment that is being changed. */
	readonly replying?: string | undefined;
	readonly editing?: string | undefined;
};

/** `open` where its last line's text is now, so a renewed review doesn't move what is being written. */
export function placed(open: Open | undefined, code: readonly CodeLine[]): Open | undefined {
	if (open?.writing === undefined) return open;
	const { side } = open.lines;
	const { text } = open.writing;
	const last = lastOf(open.lines);
	const same = code.flatMap((one) => {
		const number = side === "head" ? one.n : one.o;
		return number === undefined || one.t !== text ? [] : [number];
	});
	if (same.length === 0) return open;
	const by = same.reduce((a, b) => (Math.abs(b - last) < Math.abs(a - last) ? b : a)) - last;
	if (by === 0) return open;
	const { line, endLine } = open.lines;
	return {
		...open,
		lines: {
			...open.lines,
			line: Math.max(1, line + by),
			...(endLine === undefined ? {} : { endLine: endLine + by }),
		},
	};
}

type InCodeProps = {
	readonly client: ReviewClient;
	readonly open: Open;
	readonly pull: About["pull"];
	readonly onOpen: (open: Open) => void;
	readonly onClose: () => void;
};

export function InCode({ client, open, pull, onOpen, onClose }: InCodeProps) {
	const { lines, writing, replying, editing } = open;
	const onGitHub = pull !== undefined;
	if (writing !== undefined) {
		return (
			<Composer
				client={client}
				focus={writing.focus}
				key={`${lines.path} ${writing.text} ${writing.kind}`}
				onClose={onClose}
				onDone={onClose}
				onGitHub={onGitHub}
				writing={{ what: "new", lines, kind: writing.kind }}
			/>
		);
	}
	const { threads, drafts } = client.known();
	const said = saidAt(threads, drafts, lines.path, lines.side, lastOf(lines));
	return (
		<>
			{said.threads.map((thread) => (
				<Talk
					client={client}
					focus
					key={thread.id}
					onReplying={(now) => (now ? onOpen({ lines, replying: thread.id }) : onClose())}
					replying={replying === thread.id}
					thread={thread}
				/>
			))}
			{said.drafts.map((draft) => (
				<Mine
					client={client}
					draft={draft}
					editing={editing === draft.id}
					key={draft.id}
					onEdit={(now) => (now ? onOpen({ lines, editing: draft.id }) : onClose())}
					onGitHub={onGitHub}
				/>
			))}
		</>
	);
}
