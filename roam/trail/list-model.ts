import type { ListHost, ListPull, ListSection } from "./list-messages.ts";

export const SECTIONS: readonly ListSection[] = ["waiting", "requested", "yours", "watching", "done"];

/** What the list shows of all there is. */
export type View = {
	/** Every one but done when there is none. */
	readonly section?: ListSection;
	readonly host?: string;
	readonly repo?: string;
	readonly filter: string;
};
export type Scope = Pick<View, "host" | "repo">;

export const keyOf = ({ host, repo, number, discussion = false }: ListPull) =>
	`${host}/${repo}${discussion ? "¶" : "#"}${number}`;

/** The pull requests in `view`, each section's in the order trail gave them. */
export function shownIn(pulls: readonly ListPull[], view: View): readonly ListPull[] {
	const words = view.filter.toLowerCase().split(/\s+/);
	const isIn = (pull: ListPull) =>
		(view.host === undefined || pull.host === view.host) &&
		(view.repo === undefined || pull.repo === view.repo) &&
		words.every((word) => `#${pull.number} ${pull.title} ${pull.author} ${pull.repo}`.toLowerCase().includes(word));
	return SECTIONS.filter((section) => (view.section === undefined ? section !== "done" : section === view.section))
		.flatMap((section) => pulls.filter((pull) => pull.section === section))
		.filter(isIn);
}

export type Place = Scope & {
	readonly name: string;
	readonly count: number;
	readonly error?: string;
};
/** The hosts and their repositories for the list's side, and how many with nothing open it leaves out. */
export function placesOf(
	hosts: readonly ListHost[],
	pulls: readonly ListPull[],
	now: Scope,
	{ every, folded }: { readonly every: boolean; readonly folded: ReadonlySet<string> },
): { readonly places: readonly Place[]; readonly quiet: number } {
	const open = pulls.filter(({ section }) => section !== "done");
	let quiet = 0;
	const places = hosts
		.filter(({ listed }) => listed)
		.flatMap(({ name: host, error, repos }): readonly Place[] => {
			const here = open.filter((pull) => pull.host === host);
			const under = repos.flatMap(({ name }): readonly Place[] => {
				const count = here.filter(({ repo }) => repo === name).length;
				if (count > 0 || every || (now.host === host && now.repo === name))
					return [{ host, repo: name, name, count }];
				quiet++;
				return [];
			});
			const top = { host, name: host, count: here.length, ...(error === undefined ? {} : { error }) };
			return folded.has(host) ? [top] : [top, ...under];
		});
	return { places, quiet };
}

/** The number before the title, as a discussion's or a pull request's. */
export const numberOf = ({ discussion = false, number }: ListPull) => `${discussion ? "¶" : "#"}${number}`;
