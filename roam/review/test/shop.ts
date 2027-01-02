import { readFileSync } from "node:fs";
import type { About, Answers, Marks, Outline } from "../../trail/review-messages.ts";
import type { Files } from "../model.ts";

/** What trail said of a real review: a shop that now retries its payments. */
type Shop = {
	readonly about: About;
	readonly outline: Outline;
	readonly marks: Marks;
	readonly files: Readonly<Record<string, { readonly lines: Answers["lines"]; readonly names: Answers["names"] }>>;
};
export const shop = JSON.parse(readFileSync(new URL("shop.json", import.meta.url), "utf8")) as Shop;

export const shopFiles: Files = Object.fromEntries(
	Object.entries(shop.files).map(([path, { lines, names }]) => [
		path,
		{ lines: lines.lines, engine: lines.engine, names: names.names, calls: names.calls },
	]),
);
