import assert from "node:assert/strict";
import { it } from "node:test";
import { type TrailRoute, trailRoute } from "../route.ts";

const range = { repo: "/home/ana/my work~1/api", base: "origin/main", head: "feat/olá%20x" };

it("keeps a review and its file in the address, with nothing a server refuses in a path", () => {
	const routes: TrailRoute[] = [
		null,
		{ range },
		{ range, path: "internal/server/open.go" },
		{ range: { repo: ".", base: "..", head: "HEAD" }, path: "a" },
	];
	for (const route of routes) {
		const segments = trailRoute.format(route);
		for (const segment of segments) assert.match(segment, /^(?!\.+$)[\w.~!'()*-]+$/);
		assert.deepEqual(trailRoute.parse(segments), { value: route, inner: [] });
	}
});

it("refuses an address it can't read", () => {
	for (const segments of [["repo"], ["repo", "main"], ["repo", "main", "HEAD", "a", "b"], ["~zz", "main", "HEAD"]]) {
		assert.equal(trailRoute.parse(segments), undefined);
	}
});
