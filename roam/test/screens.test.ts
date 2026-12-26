import assert from "node:assert/strict";
import { readdir, readFile } from "node:fs/promises";
import { join } from "node:path";
import { afterEach, beforeEach, describe, it } from "node:test";
import { BACKGROUND_CONTEXT as context, isChordError } from "@earendil-works/pi-roam/v1";
import { MyTrail } from "../own.ts";
import { CLOSE_MOVED, CLOSE_REFUSED } from "../screen-messages.ts";
import { fake, type Pi, piWithTrail, running, Screen } from "./pi.ts";

const PATH = process.env.PATH ?? "";
const EMPTY = "Nothing yet. Add the repositories you review in settings.";
const SETTINGS = "\x1b3";

let pi: Pi;
beforeEach(async () => {
	pi = await piWithTrail();
});
afterEach(async () => {
	process.env.PATH = PATH;
	await pi.close();
	assert.deepEqual(running(), [], "trail ends with the Pi Roam server");
});

describe("a screen", () => {
	it("shows trail, and takes keys", async () => {
		const ana = await pi.join("Ana");
		const screen = await ana.open("one");
		await screen.shows(EMPTY);
		screen.send({ input: SETTINGS });
		await screen.shows("+ add a host");
	});

	it("goes on where it was after a reload", async () => {
		const ana = await pi.join("Ana");
		const before = await ana.open("one");
		await before.shows(EMPTY);
		before.send({ input: SETTINGS });
		await before.shows("+ add a host");
		before.socket.close();
		await before.closed;
		await (await ana.open("one")).shows("+ add a host");
	});

	it("moves to the tab that opened it last", async () => {
		const ana = await pi.join("Ana");
		const first = await ana.open("one");
		await first.shows(EMPTY);
		await (await ana.open("one")).shows(EMPTY);
		assert.equal(await first.closed, CLOSE_MOVED);
	});

	it("says so when the person quits, and starts again when asked", async () => {
		const ana = await pi.join("Ana");
		const screen = await ana.open("one");
		await screen.shows(EMPTY);
		screen.send({ input: "\x03" });
		assert.equal(await screen.ended(), undefined);
		await (await ana.open("one")).shows(EMPTY);
	});

	it("runs in one trail for everyone", async () => {
		const [ana, bruno] = [await pi.join("Ana"), await pi.join("Bruno")];
		await (await ana.open("one")).shows(EMPTY);
		await (await bruno.open("one")).shows(EMPTY);
		assert.equal(running().length, 1);
	});
});

describe("whose screen", () => {
	it("is the signed-in person's, whatever name the page gives it", async () => {
		const [ana, bruno] = [await pi.join("Ana"), await pi.join("Bruno")];
		const hers = await ana.open("same-name");
		await hers.shows(EMPTY);
		hers.send({ input: SETTINGS });
		await hers.shows("+ add a host");
		const his = await bruno.open("same-name");
		await his.shows(EMPTY);
		his.send({ input: "?" });
		await his.shows("next and previous screen");
		assert.ok(!hers.text.includes("next and previous screen"));
		assert.equal(hers.socket.readyState, WebSocket.OPEN);
	});

	it("needs a sign-in", async () => {
		const ana = await pi.join("Ana");
		const { pathname } = new URL(await ana.address("one"), "http://pi");
		await assert.rejects(new Screen(`ws://127.0.0.1:${pi.server.port}${pathname}`).opened, /refused/);
	});

	it("is never an agent's or the server's", async () => {
		await assert.rejects(
			pi.server.host.root((ctx) => ctx.get(MyTrail, {}), context),
			(error) => isChordError(error) && error.code === "forbidden",
		);
	});

	it("takes only a size and what is typed", async () => {
		const ana = await pi.join("Ana");
		for (const message of [
			'{"start":{"person":"bruno"}}',
			'{"screen":"x","end":true}',
			"nonsense",
			'{"size":[0,9]}',
		]) {
			const screen = await ana.open(`tab-${message.length}`);
			await screen.shows(EMPTY);
			screen.socket.send(message);
			assert.equal(await screen.closed, CLOSE_REFUSED, message);
		}
	});
});

describe("a token", () => {
	const SECRET = "github_pat_ana_secret";

	it("is its person's alone, and restarts their screens", async () => {
		const [ana, bruno] = [await pi.join("Ana"), await pi.join("Bruno")];
		const [hers, his] = [await ana.open("one"), await bruno.open("one")];
		await hers.shows(EMPTY);
		await his.shows(EMPTY);
		await ana.saveToken("github.com", ` ${SECRET}\n`);
		assert.equal(await hers.closed, 1012);
		assert.equal(his.socket.readyState, WebSocket.OPEN);

		const again = await ana.open("one");
		await again.shows(EMPTY);
		again.send({ input: SETTINGS });
		await again.shows("github.com");
		his.send({ input: SETTINGS });
		await his.shows("+ add a host");
		assert.ok(!his.text.includes("github.com"));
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
		assert.match((await (await ana.open("one")).ended()) ?? "", /isn't on the PATH/);
	});

	it("says that Go is missing when it has to build trail", async () => {
		await pi.close();
		pi = await piWithTrail({ source: true });
		process.env.PATH = "";
		const ana = await pi.join("Ana");
		assert.match((await (await ana.open("one")).ended()) ?? "", /go isn't on the PATH[\s\S]*install Go/);
	});

	it("says why it stopped, with its last words", async () => {
		await fake("trail", '#!/bin/sh\necho "usage: trail" >&2; exit 2');
		const ana = await pi.join("Ana");
		assert.match(
			(await (await ana.open("one")).ended()) ?? "",
			/^trail stopped \(exit code 2\)[\s\S]*update trail[\s\S]*usage: trail/,
		);
	});

	it("is built from the source the plugin came with, whatever trail the settings name", async () => {
		await pi.close();
		await fake("trail", "#!/bin/sh\nexit 3");
		await fake("go", '#!/bin/sh\necho "go $*" >&2; exit 4');
		pi = await piWithTrail({ source: true, settings: { onePerson: false, trail: "trail" } });
		const ana = await pi.join("Ana");
		const error = (await (await ana.open("one")).ended()) ?? "";
		assert.match(error, /exit code 4[\s\S]*go -C \S+ run \.\/cmd\/trail sessions /);
	});

	it("says when it answers something that isn't JSON", async () => {
		await fake("trail", "#!/bin/sh\necho oops; exec sleep 60");
		const ana = await pi.join("Ana");
		assert.match((await (await ana.open("one")).ended()) ?? "", /isn't JSON: oops/);
	});

	it("starts again after a crash", async () => {
		const ana = await pi.join("Ana");
		const screen = await ana.open("one");
		await screen.shows(EMPTY);
		process.kill(running()[0]!, "SIGKILL");
		assert.match((await screen.ended()) ?? "", /SIGKILL/);
		await (await ana.open("one")).shows(EMPTY);
	});
});
