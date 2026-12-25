import type { RouteShape } from "@earendil-works/pi-roam/v1/web";

export type Range = { readonly repo: string; readonly base: string; readonly head: string };
export type TrailRoute = { readonly range: Range; readonly path?: string } | null;

export const trailRoute: RouteShape<TrailRoute> = {
	parse: (segments) => {
		if (segments.length === 0) return { value: null, inner: [] };
		if (segments.length < 3 || segments.length > 4) return undefined;
		try {
			const [repo, base, head, path] = segments.map(decode) as [string, string, string, string?];
			return { value: { range: { repo, base, head }, ...(path === undefined ? {} : { path }) }, inner: [] };
		} catch (error) {
			if (error instanceof URIError) return undefined;
			throw error;
		}
	},
	format: (value) => {
		if (value === null) return [];
		const { range, path } = value;
		return [range.repo, range.base, range.head, ...(path === undefined ? [] : [path])].map(encode);
	},
};

/** Pi Roam's server refuses `%2F` in an address, so `~` stands for the `%` of an escape. */
const encode = (text: string) => {
	const escaped = encodeURIComponent(text).replaceAll("~", "%7E");
	return (/^\.+$/.test(escaped) ? escaped.replaceAll(".", "%2E") : escaped).replaceAll("%", "~");
};
const decode = (segment: string) => decodeURIComponent(segment.replaceAll("~", "%"));
