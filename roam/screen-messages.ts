import { int, obj, opt, type Static, str, tuple } from "@earendil-works/pi-roam/v1";

const Cells = int({ min: 1, max: 1000 });

/** What a page may send: how large it is, and what a terminal would send for a key, a paste or a click. */
export const FromPage = obj({ size: opt(tuple([Cells, Cells])), input: opt(str({ max: 512 * 1024 })) });
export type FromPage = Static<typeof FromPage>;

/** Cells in one style: their text, the style's SGR parameters, and the width where a font may not know it. */
export type Stretch = readonly [text: string, style: string, width?: number];

export type ToPage = {
	readonly rows?: Readonly<Record<string, readonly Stretch[]>>;
	readonly height?: number;
	readonly copy?: string;
	readonly open?: string;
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
