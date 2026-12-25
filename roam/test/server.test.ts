import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { chmod, mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { delimiter, join } from "node:path";
import { after, afterEach, before, describe, it } from "node:test";
import { fileURLToPath } from "node:url";
import {
	type Context,
	BACKGROUND_CONTEXT as context,
	isChordError,
	type PiRoamPrincipal,
	type Reference,
} from "@earendil-works/pi-roam/v1";
import { owner, person, testPlugin } from "@earendil-works/pi-roam/v1/testing";
import { Reviewer } from "../own.ts";
import { repository } from "./repository.ts";

const ROOT = fileURLToPath(new URL("../", import.meta.url));
const PATH = process.env.PATH ?? "";

const children = () =>
	execFileSync("ps", ["-A", "-o", "pid=,ppid=,comm="], { encoding: "utf8" })
		.split("\n")
		.map((line) => line.trim().split(/\s+/))
		.filter(([, parent, command]) => parent === String(process.pid) && command === "trail-server")
		.map(([pid]) => Number(pid));

let server: Awaited<ReturnType<typeof testPlugin>>;
let repo: string;
const folders: string[] = [];

const as = <T>(
	principal: PiRoamPrincipal,
	run: (reviewer: Reference<typeof Reviewer>, ctx: Context) => Promise<T>,
): Promise<T> => server.host.root(async (ctx) => run(await ctx.get(Reviewer, {}), ctx), context, { principal });

const saying = (words: RegExp) => (error: unknown) => {
	assert.ok(isChordError(error), String(error));
	assert.match(error.message, words);
	return true;
};

before(async () => {
	repo = await repository(
		{ "greet.go": 'package greet\n\nfunc Hi() string {\n\treturn "hi"\n}\n', "logo.bin": new Uint8Array([0, 1, 2]) },
		{ "greet.go": 'package greet\n\nfunc Hi() string {\n\treturn "olá"\n}\n', "logo.bin": new Uint8Array([0, 3, 4]) },
	);
	folders.push(repo);
});
after(async () => {
	for (const folder of folders) await rm(folder, { recursive: true, force: true });
});
afterEach(async () => {
	await server.close(context);
	process.env.PATH = PATH;
	assert.deepEqual(children(), [], "trail-server ends with the Roam server");
});

const start = async () => {
	server = await testPlugin(ROOT, { kind: "server" }, context);
};

const fakeTrailServer = async (script: string) => {
	const dir = await mkdtemp(join(tmpdir(), "trail-fake-"));
	folders.push(dir);
	await writeFile(join(dir, "trail-server"), `#!/bin/sh\n${script}\n`);
	await chmod(join(dir, "trail-server"), 0o755);
	process.env.PATH = `${dir}${delimiter}${PATH}`;
};

describe("a review", () => {
	it("opens two revisions and answers a file's diff", async () => {
		await start();
		await as(await owner(server, context), async (reviewer, ctx) => {
			const { review, files } = await reviewer.open({ repo, base: "main", head: "feature" }, ctx);
			assert.deepEqual(files, [
				{ path: "greet.go", status: "modified", binary: false },
				{ path: "logo.bin", status: "modified", binary: true },
			]);
			const diff = await reviewer.fileDiff({ review, path: "greet.go" }, ctx);
			assert.equal(diff.newLines[3], '\treturn "olá"');
			assert.deepEqual(
				diff.newChanges.map(({ line }) => line),
				[4],
			);
		});
	});

	it("starts one trail-server for every review", async () => {
		await start();
		const machineOwner = await owner(server, context);
		const range = { repo, base: "main", head: "feature" };
		await as(machineOwner, (reviewer, ctx) => reviewer.open(range, ctx));
		await as(machineOwner, (reviewer, ctx) => reviewer.open(range, ctx));
		assert.equal(children().length, 1);
	});

	it("says what trail-server answered when a revision doesn't exist", async () => {
		await start();
		await as(await owner(server, context), (reviewer, ctx) =>
			assert.rejects(reviewer.open({ repo, base: "main", head: "nope" }, ctx), saying(/nope/)),
		);
	});

	it("keeps the 20 newest reviews open", async () => {
		await start();
		await as(await owner(server, context), async (reviewer, ctx) => {
			const opened: string[] = [];
			for (let i = 0; i < 21; i++) {
				opened.push((await reviewer.open({ repo, base: "main", head: "feature" }, ctx)).review);
			}
			await assert.rejects(
				reviewer.fileDiff({ review: opened[0]!, path: "greet.go" }, ctx),
				saying(/no longer open/),
			);
			await reviewer.fileDiff({ review: opened[1]!, path: "greet.go" }, ctx);
		});
	});
});

describe("trail-server failing", () => {
	it("says it isn't on the PATH", async () => {
		const git = execFileSync("sh", ["-c", "command -v git"], { encoding: "utf8" }).trim();
		const dir = await mkdtemp(join(tmpdir(), "trail-path-"));
		folders.push(dir);
		execFileSync("ln", ["-s", git, join(dir, "git")]);
		await start();
		process.env.PATH = dir;
		await as(await owner(server, context), (reviewer, ctx) =>
			assert.rejects(reviewer.open({ repo, base: "main", head: "feature" }, ctx), saying(/isn't on the PATH/)),
		);
		process.env.PATH = PATH;
	});

	it("says why it stopped, with its last words", async () => {
		await fakeTrailServer('echo "config is broken" >&2; exit 3');
		await start();
		await as(await owner(server, context), (reviewer, ctx) =>
			assert.rejects(
				reviewer.open({ repo, base: "main", head: "feature" }, ctx),
				saying(/exit code 3[\s\S]*config is broken/),
			),
		);
	});

	it("says when it answers something that isn't JSON", async () => {
		await fakeTrailServer("echo oops; exec sleep 60");
		await start();
		await as(await owner(server, context), (reviewer, ctx) =>
			assert.rejects(reviewer.open({ repo, base: "main", head: "feature" }, ctx), saying(/isn't JSON: oops/)),
		);
	});

	it("starts again after a crash, and refuses the reviews the crashed one held", async () => {
		await start();
		await as(await owner(server, context), async (reviewer, ctx) => {
			const range = { repo, base: "main", head: "feature" };
			const { review } = await reviewer.open(range, ctx);
			const [crashed] = children();
			process.kill(crashed!, "SIGKILL");
			while (children().includes(crashed!)) await new Promise((resolve) => setTimeout(resolve, 10));
			const again = await reviewer.open(range, ctx);
			await assert.rejects(reviewer.fileDiff({ review, path: "greet.go" }, ctx), saying(/no longer open/));
			await reviewer.fileDiff({ review: again.review, path: "greet.go" }, ctx);
		});
	});
});

describe("who may review", () => {
	it("refuses anyone but the owner, and starts nothing", async () => {
		await start();
		const leo = await person(server, { name: "Leo" }, context);
		await assert.rejects(
			as(leo, async () => {}),
			(error) => isChordError(error) && error.code === "forbidden",
		);
		assert.deepEqual(children(), []);
	});
});
