import type { ReviewTarget } from "../trail/review-messages.ts";

type Pull = NonNullable<ReviewTarget["pull"]>;

const LINK = /^https?:\/\/([^/\s]+)\/([\w.-]+\/[\w.-]+)\/pull\/(\d+)(?:[/?#]\S*)?$/;
const SHORT = /^([\w.-]+\/[\w.-]+)#(\d+)$/;

/** The pull request `text` names, by its link or as `owner/repo#12` on the first of `hosts`; none on another host. */
export function pullIn(text: string, hosts: readonly string[]): Pull | undefined {
	const link = LINK.exec(text.trim());
	const short = SHORT.exec(text.trim());
	const [host, repo, number] = link !== null ? link.slice(1) : short !== null ? [hosts[0], ...short.slice(1)] : [];
	if (host === undefined || repo === undefined || !hosts.includes(host) || !(Number(number) > 0)) return undefined;
	return { host, repo, number: Number(number) };
}
