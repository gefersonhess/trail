import assert from "node:assert/strict";
import { mkdir, mkdtemp, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, it } from "node:test";
import { BACKGROUND_CONTEXT as context, isChordError } from "@earendil-works/pi-roam/v1";
import type { ListParts } from "../list-messages.ts";
import { MyTrail } from "../own.ts";
import { CLOSE_MOVED, type ToPage } from "../review-messages.ts";
import { fake, type Pi, piWithTrail, running, type Someone, Wire } from "./pi.ts";

const PATH = process.env.PATH ?? "";
const CONFIG_HOME = process.env.XDG_CONFIG_HOME;

type ListWire = Wire<ToPage<ListParts>>;

let pi: Pi;
let wires: ListWire[];
beforeEach(async () => {
	pi = await piWithTrail();
	wires = [];
});
afterEach(async () => {
	process.env.PATH = PATH;
	for (const { socket } of wires) socket.close();
	await pi.close();
	assert.deepEqual(running(), [], "trail ends with the Pi Roam server");
});

/** A page with the list of `someone`'s pull requests. */
const open = async (someone: Someone, tab = "one"): Promise<ListWire> => {
	const wire: ListWire = new Wire(pi.server, someone.principal, await someone.review(tab, { list: true }));
	wires.push(wire);
	await wire.opened;
	return wire;
};

/** The hosts the person set something for. */
const hostsOn = async (wire: ListWire): Promise<readonly string[]> => {
	const hosts = () => wire.messages.findLast(({ parts }) => parts?.hosts !== undefined)?.parts?.hosts;
	await wire.until(
		() => hosts() !== undefined,
		() => `the list, last ${JSON.stringify(wire.messages.at(-1))}`,
	);
	return hosts()!.flatMap(({ name, listed }) => (listed ? [name] : []));
};

const endOf = async (wire: ListWire): Promise<string> => {
	await wire.until(
		() => wire.messages.at(-1)?.end === true,
		() => "the end",
	);
	return wire.messages.at(-1)?.error ?? "";
};

describe("a page of trail's", () => {
	it("is served by one trail for everyone", async () => {
		for (const name of ["Ana", "Bruno"]) await hostsOn(await open(await pi.join(name)));
		assert.equal(running().length, 1);
	});

	it("moves to the tab that opened it last, and is its person's whatever name the page gives it", async () => {
		const [ana, bruno] = [await pi.join("Ana"), await pi.join("Bruno")];
		const first = await open(ana, "same-name");
		await hostsOn(first);
		await hostsOn(await open(bruno, "same-name"));
		assert.equal(first.socket.readyState, WebSocket.OPEN);
		await hostsOn(await open(ana, "same-name"));
		assert.equal(await first.closed, CLOSE_MOVED);
	});

	it("needs a sign-in", async () => {
		const ana = await pi.join("Ana");
		const wire = new Wire(pi.server, undefined, await ana.review("one", { list: true }));
		await assert.rejects(wire.opened, /refused/);
	});

	it("is never an agent's or the server's", async () => {
		await assert.rejects(
			pi.server.host.root((ctx) => ctx.get(MyTrail, {}), context),
			(error) => isChordError(error) && error.code === "forbidden",
		);
	});
});

describe("a token", () => {
	const SECRET = "github_pat_ana_secret";

	it("is its person's alone, and has their pages open again", async () => {
		const [ana, bruno] = [await pi.join("Ana"), await pi.join("Bruno")];
		const [hers, his] = [await open(ana), await open(bruno)];
		for (const wire of [hers, his]) await hostsOn(wire);
		await ana.saveToken("github.com", ` ${SECRET}\n`);
		assert.equal(await hers.closed, 1012);
		assert.equal(his.socket.readyState, WebSocket.OPEN);
		await hostsOn(await open(ana));
	});

	it("is said to be saved, and never told", async () => {
		const [ana, bruno] = [await pi.join("Ana"), await pi.join("Bruno")];
		await ana.saveToken("github.com", SECRET);
		assert.deepEqual(await ana.hosts(), [{ host: "github.com", saved: true }]);
		assert.deepEqual(await bruno.hosts(), [{ host: "github.com", saved: false }]);
		for (const folder of [pi.state, pi.server.dataDir, join(pi.server.dataDir, "..")]) {
			for (const file of await readdir(folder, { recursive: true, withFileTypes: true })) {
				if (!file.isFile()) continue;
				const text = await readFile(join(file.parentPath, file.name)).catch(() => "");
				assert.ok(!text.includes(SECRET), join(file.parentPath, file.name));
			}
		}
		await ana.removeToken("github.com");
		assert.deepEqual(await ana.hosts(), [{ host: "github.com", saved: false }]);
	});

	it("is refused for a host the Pi's owner didn't list", async () => {
		const ana = await pi.join("Ana");
		await assert.rejects(ana.saveToken("evil.example", SECRET), /isn't a host of this Pi/);
	});
});

describe("trail failing", () => {
	it("says it isn't on the PATH", async () => {
		const ana = await pi.join("Ana");
		process.env.PATH = "/nowhere";
		assert.match(await endOf(await open(ana)), /isn't on the PATH/);
	});

	it("says that Go is missing when it has to build trail", async () => {
		await pi.close();
		pi = await piWithTrail({ source: true });
		process.env.PATH = "";
		assert.match(await endOf(await open(await pi.join("Ana"))), /go isn't on the PATH[\s\S]*install Go/);
	});

	it("says why it stopped, with its last words", async () => {
		await fake("trail", '#!/bin/sh\necho "usage: trail" >&2; exit 2');
		assert.match(
			await endOf(await open(await pi.join("Ana"))),
			/^trail stopped \(exit code 2\)[\s\S]*update trail[\s\S]*usage: trail/,
		);
	});

	it("is built from the source the plugin came with, whatever trail the settings name", async () => {
		await pi.close();
		await fake("trail", "#!/bin/sh\nexit 3");
		await fake("go", '#!/bin/sh\necho "go $*" >&2; exit 4');
		pi = await piWithTrail({ source: true, settings: { onePerson: false, trail: "trail" } });
		const error = await endOf(await open(await pi.join("Ana")));
		assert.match(error, /exit code 4[\s\S]*go -C \S+ run \.\/cmd\/trail sessions /);
	});

	it("says when it answers something that isn't JSON", async () => {
		await fake("trail", "#!/bin/sh\necho oops; exec sleep 60");
		assert.match(await endOf(await open(await pi.join("Ana"))), /isn't JSON: oops/);
	});

	it("starts again after a crash", async () => {
		const ana = await pi.join("Ana");
		const wire = await open(ana);
		await hostsOn(wire);
		process.kill(running()[0]!, "SIGKILL");
		assert.match(await endOf(wire), /SIGKILL/);
		await hostsOn(await open(ana));
	});
});

describe("a Pi of one person", () => {
	let home: string;
	beforeEach(async () => {
		home = await mkdtemp(join(tmpdir(), "trail-roam-terminal-"));
		await mkdir(join(home, "trail"));
		await writeFile(join(home, "trail", "config.toml"), '[[host]]\nname = "work.test"\n');
		process.env.XDG_CONFIG_HOME = home;
		await pi.close();
	});
	afterEach(async () => {
		if (CONFIG_HOME === undefined) delete process.env.XDG_CONFIG_HOME;
		else process.env.XDG_CONFIG_HOME = CONFIG_HOME;
		await rm(home, { recursive: true, force: true });
	});

	it("gives its owner their terminal's trail, and nobody else", async () => {
		pi = await piWithTrail({ settings: {} });
		const [owner, ana] = [await pi.owner(), await pi.join("Ana")];
		assert.deepEqual([await owner.terminal(), await ana.terminal()], [true, false]);
		assert.deepEqual(await hostsOn(await open(owner)), ["work.test"]);
		assert.deepEqual(await hostsOn(await open(ana)), []);
	});

	it("isn't one when its settings say so", async () => {
		pi = await piWithTrail({ settings: { onePerson: false } });
		const owner = await pi.owner();
		assert.equal(await owner.terminal(), false);
		assert.deepEqual(await hostsOn(await open(owner)), []);
	});
});
