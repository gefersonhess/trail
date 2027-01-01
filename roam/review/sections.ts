import type { ThingId } from "@earendil-works/pi-roam/v1";
import { useCallback, useEffect, useSyncExternalStore } from "react";

/** What a review shows beside its call tree. */
export type Section = "code" | "ai" | "threads" | "comments" | "commits";

const shown = new Map<ThingId | undefined, Section>();
const listeners = new Set<() => void>();
const subscribe = (listener: () => void) => {
	listeners.add(listener);
	return () => void listeners.delete(listener);
};

/** Has the review of `thing` show a section, also one that is about to open. */
export function showSection(thing: ThingId | undefined, section: Section): void {
	shown.set(thing, section);
	for (const listener of listeners) listener();
}

export const useSection = (thing: ThingId | undefined): Section =>
	useSyncExternalStore(subscribe, () => shown.get(thing) ?? "code");

/** The section the review on screen shows. It starts with its code the next time it opens. */
export function useSections(thing: ThingId | undefined): readonly [Section, (to: Section) => void] {
	useEffect(() => () => void shown.delete(thing), [thing]);
	return [useSection(thing), useCallback((to: Section) => showSection(thing, to), [thing])];
}
