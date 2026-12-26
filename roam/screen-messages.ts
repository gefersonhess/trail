import { bool, int, obj, oneOf, opt, SessionId, type Static, str, tuple } from "@earendil-works/pi-roam/v1";
import type { ChatPlace } from "./chats.ts";

const Cells = int({ min: 1, max: 1000 });
const Place = int({ min: -1, max: 10_000 });

/** What the mouse did: over a tab of the header, or a cell of a box's row. Box -1 is the popup. */
const Mouse = obj({
	tab: opt(Place),
	did: oneOf("press", "drag", "up", "down", "notes"),
	box: Place,
	row: Place,
	cell: Place,
});
export type Mouse = Static<typeof Mouse>;

/** What a page may send: how many cells it has room for, how it looks, what a terminal would send for a key or a paste, and the mouse. */
export const FromPage = obj({
	size: opt(tuple([Cells, Cells])),
	/** The chat it still shows beside the screen, said with the first size. */
	chat: opt(SessionId),
	/** Whether the page is light. */
	light: opt(bool()),
	input: opt(str({ max: 512 * 1024 })),
	mouse: opt(Mouse),
	finding: opt(obj({ id: str({ max: 100 }), do: oneOf("keep", "edit", "discard") })),
});
export type FromPage = Static<typeof FromPage>;

/**
 * Text in one style: the names of its colours and weights, and its width in cells where a font may not know it. With a
 * `slice`, those cells show one row of a picture.
 */
export type Span = readonly [text: string, style: string, cells?: number, slice?: readonly [id: number, row: number]];

/** A PNG in base64, drawn over `cols` by `rows` cells. */
export type Picture = { readonly png: string; readonly cols: number; readonly rows: number };

export type TreeStep = {
	readonly role: "entry" | "pass" | "group" | "chain" | "changed" | "added" | "deleted";
	readonly spine?: "line" | "branch" | "last" | "join";
	readonly depth?: number;
	readonly route?: true;
	readonly active?: true;
	readonly cursor?: true;
	readonly seen?: true;
	readonly method: string;
	readonly recv?: string;
	readonly add?: number;
	readonly del?: number;
	readonly badge?: string;
	readonly since?: true;
	readonly finding?: true;
	readonly async?: true;
	readonly iface?: string;
};

/** `internal/tui/page.go` says what each of these is. */
export type Row = {
	readonly k?: "head" | "rule" | "inline" | "inline ai" | "inline you";
	readonly b?: string;
	readonly s?: readonly Span[];
	readonly o?: readonly Span[];
	readonly ob?: string;
	readonly tree?: TreeStep;
};
export type Keys = readonly (readonly [key: string, does: string])[];
export type Box = {
	readonly name: string;
	readonly title: string;
	readonly tag?: string;
	readonly tone: "neutral" | "structure" | "attention" | "ai" | "context";
	readonly focused?: true;
	readonly keys?: Keys;
	readonly h: number;
	readonly rows: readonly Row[];
	readonly selected: number;
};
export type Popup = Box & { readonly under: number; readonly w: number };
export type Head = {
	readonly tabs: readonly string[];
	readonly tab: number;
	readonly title: string;
	readonly meta: readonly string[];
	readonly checks?: string;
	readonly busy?: string;
	readonly send?: true;
	readonly railPosition?: "sidebar" | "top";
	readonly theme?: string;
	readonly palette?: Readonly<Record<string, string>>;
};
export type Note = { readonly level: "done" | "warning" | "error"; readonly text: string; readonly why?: string };
export type Foot = { readonly name: string; readonly keys: Keys; readonly pending?: string; readonly global: Keys };

/** A comment the session's agent suggested, and what the reviewer did with it. */
export type Suggestion = {
	readonly id: string;
	readonly path: string;
	readonly text: string;
	readonly state: "open" | "kept" | "discarded";
};

/** The parts of a page, each sent when it changes. */
export type Parts = {
	readonly head: Head;
	readonly columns: readonly { readonly w: number; readonly boxes: number }[];
	readonly popup: Popup | null;
	readonly notes: readonly Note[];
	readonly foot: Foot;
	readonly suggestions: readonly Suggestion[];
	readonly [box: `box${number}`]: Box;
	/** One the rows show, or null once the app doesn't count on the page to have it. */
	readonly [pic: `pic${number}`]: Picture | null;
};

/** A pull request's own chat, to show beside the screen. */
export type Chat = ChatPlace & {
	readonly name: string;
	/** The person wants to write there: nothing was said yet. */
	readonly write: boolean;
};

export type ToPage = {
	readonly page?: Partial<Parts>;
	readonly copy?: string;
	readonly open?: string;
	readonly chat?: Chat;
	readonly end?: true;
	readonly error?: string;
};

/** The app ended: a new screen starts only when the person asks for one. */
export const CLOSE_ENDED = 4000;
/** The same tab's screen opened somewhere else, such as in a duplicated tab. */
export const CLOSE_MOVED = 4001;
/** The page sent something it never sends. */
export const CLOSE_REFUSED = 4002;

export const SCREEN_PATH = "screen";
