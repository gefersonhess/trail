import { useState } from "react";

/** A choice this browser remembers. */
export function useKept<T>(name: string, start: T): readonly [T, (to: T) => void] {
	const key = `gefersonhess.review.${name}`;
	const [now, set] = useState<T>(() => {
		try {
			return (JSON.parse(localStorage.getItem(key) ?? "null") as T | null) ?? start;
		} catch {
			return start;
		}
	});
	return [
		now,
		(to) => {
			localStorage.setItem(key, JSON.stringify(to));
			set(to);
		},
	];
}
