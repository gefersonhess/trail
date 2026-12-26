import assert from "node:assert/strict";
import { mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, it } from "node:test";
import { type Pi, piWithTrail } from "./pi.ts";

const CONFIG_HOME = process.env.XDG_CONFIG_HOME;
const SETTINGS = "\x1b3";

const made: string[] = [];
const folder = async () => {
	const path = await mkdtemp(join(tmpdir(), "trail-roam-terminal-"));
	made.push(path);
	return path;
};
const withSettings = async (settings: object): Promise<Pi> => {
	const dataDir = await folder();
	await writeFile(join(dataDir, "gefersonhess.trail.json"), JSON.stringify(settings));
	return piWithTrail({ dataDir });
};

let pi: Pi | undefined;
beforeEach(async () => {
	const home = await folder();
	await mkdir(join(home, "trail"));
	await writeFile(join(home, "trail", "config.toml"), '[[host]]\nname = "work.test"\n');
	process.env.XDG_CONFIG_HOME = home;
});
afterEach(async () => {
	await pi?.close();
	pi = undefined;
	if (CONFIG_HOME === undefined) delete process.env.XDG_CONFIG_HOME;
	else process.env.XDG_CONFIG_HOME = CONFIG_HOME;
	for (const path of made.splice(0)) await rm(path, { recursive: true, force: true });
});

describe("a Pi of one person", () => {
	it("gives its owner their terminal's trail, and nobody else", async () => {
		pi = await withSettings({ onePerson: true });
		const [owner, ana] = [await pi.owner(), await pi.join("Ana")];
		assert.equal(await owner.terminal(), true);
		assert.equal(await ana.terminal(), false);
		const [theirs, hers] = [await owner.open("one"), await ana.open("one")];
		theirs.send({ input: SETTINGS });
		await theirs.shows("work.test");
		hers.send({ input: SETTINGS });
		await hers.shows("+ add a host");
		assert.ok(!hers.text.includes("work.test"));
	});

	it("is only one when its settings say so", async () => {
		pi = await withSettings({});
		const owner = await pi.owner();
		assert.equal(await owner.terminal(), false);
		const screen = await owner.open("one");
		screen.send({ input: SETTINGS });
		await screen.shows("+ add a host");
		assert.ok(!screen.text.includes("work.test"));
	});
});
