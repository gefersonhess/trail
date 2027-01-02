import assert from "node:assert/strict";
import { it } from "node:test";
import { pullIn } from "../pull-in.ts";

const HOSTS = ["github.com", "ghe.test"];
const PULL = { host: "github.com", repo: "acme/shop", number: 12 };

for (const [text, want] of [
	["https://github.com/acme/shop/pull/12", PULL],
	[" https://github.com/acme/shop/pull/12/files?w=1#diff ", PULL],
	["https://ghe.test/acme/shop/pull/12", { ...PULL, host: "ghe.test" }],
	["acme/shop#12", PULL],
	["https://evil.test/acme/shop/pull/12", undefined],
	["https://github.com/acme/shop/issues/12", undefined],
	["acme/shop#0", undefined],
	["retry", undefined],
] as const) {
	it(`reads ${JSON.stringify(text)}`, () => assert.deepEqual(pullIn(text, HOSTS), want));
}
