const TAB_KEY = "gefersonhess.trail.tab";

/** This tab's name for its screens, the same after a reload. */
export function tabId(): string {
	const kept = sessionStorage.getItem(TAB_KEY);
	if (kept !== null) return kept;
	const made = crypto.randomUUID();
	sessionStorage.setItem(TAB_KEY, made);
	return made;
}
