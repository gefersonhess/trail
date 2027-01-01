import type { SessionId } from "@earendil-works/pi-roam/v1";
import { useSyncExternalStore } from "react";
import type { FromPage, Suggestion } from "./screen-messages.ts";

/** The suggestions of the Trail pane open beside a session on this page, and how to answer them. */
export type Shown = { readonly suggestions: readonly Suggestion[]; readonly send: (message: FromPage) => void };

type Board = { readonly shown: Map<SessionId, Shown>; readonly listeners: Set<() => void> };
const BOARD = Symbol.for("gefersonhess.trail.suggestions");
/** Shared by the page's two plugins, each of which has this module of its own. */
const page = globalThis as { [BOARD]?: Board };
const { shown, listeners }: Board = page[BOARD] ?? { shown: new Map(), listeners: new Set() };
page[BOARD] = { shown, listeners };

export function show(session: SessionId, now: Shown | undefined): void {
	if (now === undefined) shown.delete(session);
	else shown.set(session, now);
	for (const listener of listeners) listener();
}

const subscribe = (listener: () => void) => {
	listeners.add(listener);
	return () => void listeners.delete(listener);
};

export const useShown = (session: SessionId) => useSyncExternalStore(subscribe, () => shown.get(session));
