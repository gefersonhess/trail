import type { ThingId } from "@earendil-works/pi-roam/v1";
import { useCallback, useSyncExternalStore } from "react";

/** The places under the reviews in Pi Roam's sidebar that a review can put its call path in. */
const slots = new Map<ThingId, HTMLElement>();
const listeners = new Set<() => void>();
const subscribe = (listener: () => void) => {
	listeners.add(listener);
	return () => void listeners.delete(listener);
};

/** A ref for the element that is the place of `thing`. */
export const useRailSlotRef = (thing: ThingId) =>
	useCallback(
		(element: HTMLElement | null) => {
			if (element === null) slots.delete(thing);
			else slots.set(thing, element);
			for (const listener of listeners) listener();
		},
		[thing],
	);

/** The place of `thing`, or undefined while the sidebar is folded. */
export const useRailSlot = (thing: ThingId | undefined): HTMLElement | undefined =>
	useSyncExternalStore(subscribe, () => (thing === undefined ? undefined : slots.get(thing)));
