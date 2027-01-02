import { useMessages } from "@earendil-works/pi-roam/v1/web";
import type { About, CodeLine, Kind } from "../trail/review-messages.ts";
import { Quick, Suggested } from "./agent.tsx";
import type { ReviewClient } from "./client.ts";
import { messages } from "./messages.ts";
import { NoteBox } from "./note.tsx";
import { Composer, Mine, Talk } from "./talk.tsx";
import { type Lines, lastOf, saidAt } from "./writing.ts";

/** What is open under a line of the code: what is said on it, or a box to write in. */
export type Open = {
	readonly lines: Lines;
	/** A new comment, with the text of its last line, which it follows. */
	readonly writing?: {
		readonly kind: Kind;
		readonly text: string;
		readonly focus: boolean;
		readonly finding?: string;
	};
	/** The thread whose reply is being written, and the comment that is being changed. */
	readonly replying?: string | undefined;
	readonly editing?: string | undefined;
	/** The note that is written or changed: its id, empty for a new one. */
	readonly noting?: string | undefined;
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
	/** Opens the chat with the agent. */
	readonly onChat: () => void;
	/** Starts a comment with a text, for the person to edit. */
	readonly onWrite: (lines: Lines, kind: Kind, text: string, finding?: string) => void;
};

export function InCode({ client, open, pull, onOpen, onClose, onChat, onWrite }: InCodeProps) {
	const { t } = useMessages(messages);
	const { lines, writing, replying, editing } = open;
	const onGitHub = pull !== undefined;
	if (open.noting !== undefined) {
		const note = client.known().notes?.find(({ id }) => id === open.noting);
		return <NoteBox client={client} key={open.noting} lines={lines} note={note} onClose={onClose} />;
	}
	if (writing !== undefined) {
		return (
			<Composer
				client={client}
				focus={writing.focus}
				key={`${lines.path} ${writing.text} ${writing.kind}`}
				onClose={onClose}
				onDone={() => onOpen({ lines })}
				onGitHub={onGitHub}
				writing={{
					what: "new",
					lines,
					kind: writing.kind,
					...(writing.finding === undefined ? {} : { finding: writing.finding }),
				}}
			/>
		);
	}
	const { threads, drafts, ai } = client.known();
	const said = saidAt(threads, drafts, ai, lines.path, lines.side, lastOf(lines));
	return (
		<>
			{said.threads.map((thread) => (
				<Talk
					client={client}
					focus
					key={thread.id}
					onChat={onChat}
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
			{said.findings.map((finding) => (
				<Suggested
					client={client}
					finding={finding}
					key={finding.id}
					onEdit={({ id, kind, text }) => onWrite(placeOf(finding, lines), kind, text, id)}
				/>
			))}
			{said.asked.map((asked) => (
				<Quick
					asked={asked}
					client={client}
					key={asked.id}
					onChat={onChat}
					title={t("youAskedAbout", asked.line ?? 0, lastOf(placeOf(asked, lines)))}
					use={{
						label: t("makeComment"),
						take: (text) => onWrite(placeOf(asked, lines), "blocking", text),
					}}
				/>
			))}
		</>
	);
}

/** The lines something is on, which end at the line that is open. */
const placeOf = ({ line, endLine }: Partial<Lines>, { path, side, ...open }: Lines): Lines =>
	line === undefined ? { path, side, ...open } : { path, side, line, ...(endLine === undefined ? {} : { endLine }) };
