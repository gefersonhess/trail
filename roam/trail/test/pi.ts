import { execFileSync } from "node:child_process";
import { chmod, cp, mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { basename, delimiter, join } from "node:path";
import { fileURLToPath } from "node:url";
import {
	type Context,
	BACKGROUND_CONTEXT as context,
	type PiRoamPrincipal,
	type Reference,
	type SessionId,
	until,
} from "@earendil-works/pi-roam/v1";
import { FileVaultKind } from "@earendil-works/pi-roam/v1/secrets";
import { OneThing } from "@earendil-works/pi-roam/v1/server";
import { owner, person, type TestServer, testServer } from "@earendil-works/pi-roam/v1/testing";
import { MyTrail } from "../own.ts";
import type { ReviewTarget } from "../review-messages.ts";
import type { FromPage, Parts, Span, ToPage } from "../screen-messages.ts";

const ROOT = fileURLToPath(new URL("../../", import.meta.url));

const folder = (name: string) => mkdtemp(join(tmpdir(), `trail-roam-${name}-`));

/** Puts a stand-in for a program first on the PATH, for its test to take off again. */
export async function fake(name: "trail" | "go", program: string): Promise<void> {
	const dir = await folder("fake");
	await writeFile(join(dir, name), program);
	await chmod(join(dir, name), 0o755);
	process.env.PATH = `${dir}${delimiter}${process.env.PATH}`;
}

export type Pi = {
	readonly server: TestServer;
	/** Where trail keeps its files. */
	readonly state: string;
	readonly join: (name: string) => Promise<Someone>;
	/** Whoever the machine belongs to. */
	readonly owner: () => Promise<Someone>;
	readonly close: () => Promise<void>;
};

/** A real Pi Roam server with this plugin, installed as people do: without its own copy of Pi Roam. `source` puts trail's
 * own beside it, as in the repository. Without `settings`, its owner is like everybody else. `review` puts the
 * plugin of the reviews beside it. */
export async function piWithTrail({
	plugins = [],
	source = false,
	review = false,
	settings = { onePerson: false },
	...options
}: Partial<Parameters<typeof testServer>[0]> & {
	readonly source?: boolean;
	readonly review?: boolean;
	readonly settings?: object;
} = {}): Promise<Pi> {
	const [root, state, home] = [await folder("plugin"), await folder("state"), await folder("data")];
	const dataDir = join(home, "pi");
	await mkdir(dataDir);
	await writeFile(join(dataDir, "gefersonhess.trail.json"), JSON.stringify(settings));
	const repository = join(root, "roam");
	if (source) await mkdir(join(root, "cmd", "trail"), { recursive: true });
	const installed = (path: string) => !["node_modules", "test"].includes(basename(path));
	await cp(ROOT, repository, { recursive: true, filter: installed });
	process.env.XDG_STATE_HOME = state;
	const server = await testServer(
		{
			plugins: [join(repository, "trail"), ...(review ? [join(repository, "review")] : []), ...plugins],
			dataDir,
			...options,
		},
		context,
	);
	// The vault's key comes a moment after a Pi's first start, and a token needs it.
	await server.host.root(async (ctx) => {
		const vault = (await ctx.get(OneThing, { kind: FileVaultKind.name })).thing;
		await until(vault, (id) => id !== "", ctx);
	}, context);
	const screens: Screen[] = [];
	return {
		server,
		state,
		join: async (name) => someone(server, await person(server, { name }, context), screens),
		owner: async () => someone(server, await owner(server, context), screens),
		close: async () => {
			for (const screen of screens) screen.socket.close();
			await server.close(context);
			for (const made of [root, state, home]) await rm(made, { recursive: true, force: true });
		},
	};
}

export type Someone = Awaited<ReturnType<typeof someone>>;

async function someone(server: TestServer, principal: PiRoamPrincipal, screens: Screen[]) {
	const client = await server.client(principal, context);
	const call = <T>(run: (mine: Reference<typeof MyTrail>, ctx: Context) => Promise<T>): Promise<T> =>
		client.root(async (ctx) => run(await ctx.get(MyTrail, {}), ctx), context);
	const address = async (tab: string, session?: SessionId) =>
		(await call((mine, ctx) => mine.screen({ tab, ...(session === undefined ? {} : { session }) }, ctx))).url;
	return {
		client,
		principal,
		discussedIn: () => call(async (mine) => mine.discussedIn.value),
		address,
		review: async (tab: string, target: ReviewTarget) =>
			(await call((mine, ctx) => mine.review({ tab, target }, ctx))).url,
		waiting: () => call(async (mine) => mine.waiting.value),
		terminal: () => call(async (mine) => mine.terminal.value),
		sawReviews: () => call((mine, ctx) => mine.sawReviews(ctx)),
		hosts: () => call(async (mine) => mine.hosts.value),
		saveToken: (host: string, token: string) => call((mine, ctx) => mine.saveToken({ host, token }, ctx)),
		removeToken: (host: string) => call((mine, ctx) => mine.removeToken({ host }, ctx)),
		open: async (tab: string, session?: SessionId, chat?: SessionId) => {
			const screen = new Screen(server, principal, await address(tab, session));
			screens.push(screen);
			await screen.opened;
			screen.send({ size: [120, 40], ...(chat === undefined ? {} : { chat }) });
			return screen;
		},
	};
}

const textOf = (spans: readonly Span[]) => spans.map(([text]) => text).join("");

/** A page's end of a socket: what it was told. */
export class Wire<Told> {
	readonly socket: WebSocket;
	readonly opened: Promise<void>;
	readonly closed: Promise<number>;
	readonly messages: Told[] = [];
	#heard: (() => void)[] = [];

	/** As `principal`, or as nobody: a test's sign-in is a header, and only a real one can be put in an address. */
	constructor({ port, token: tokenOf }: TestServer, principal: PiRoamPrincipal | undefined, address: string) {
		const url = `ws://127.0.0.1:${port}${new URL(address, "http://pi").pathname}`;
		const token = principal === undefined ? undefined : tokenOf(principal);
		// Node's own option, which the browser's type doesn't have.
		const options = token === undefined ? undefined : { headers: { authorization: `Bearer ${token}` } };
		this.socket = new WebSocket(url, options as unknown as undefined);
		this.opened = new Promise((resolve, reject) => {
			this.socket.onopen = () => resolve();
			this.socket.onerror = () => reject(new Error("refused"));
		});
		this.closed = new Promise((resolve) => {
			this.socket.onclose = ({ code }) => resolve(code);
		});
		this.socket.onmessage = ({ data }) => {
			const message = JSON.parse(String(data)) as Told;
			this.messages.push(message);
			for (const heard of this.#heard.splice(0)) heard();
		};
	}

	send(message: object): void {
		this.socket.send(JSON.stringify(message));
	}

	async until(done: () => boolean, what: () => string): Promise<void> {
		const late = Date.now() + 60_000;
		while (!done()) {
			if (Date.now() > late) throw new Error(`never came: ${what()}`);
			await new Promise<void>((resolve) => {
				const timer = setTimeout(resolve, 1_000);
				this.#heard.push(() => {
					clearTimeout(timer);
					resolve();
				});
			});
		}
	}
}

/** A page's end of a screen, and the text it shows now. */
export class Screen extends Wire<ToPage> {
	get text(): string {
		const page: Partial<Parts> = Object.assign({}, ...this.messages.map((message) => message.page));
		const { columns = [], popup, notes = [] } = page;
		const count = columns.reduce((sum, { boxes }) => sum + boxes, 0);
		const boxes = Array.from({ length: count }, (_, i) => page[`box${i}`]);
		return [popup, ...boxes]
			.flatMap((box) => [box?.title, ...(box?.rows ?? []).map(({ s = [], o = [] }) => textOf([...s, ...o]))])
			.concat(notes.map(({ text }) => text))
			.join("\n");
	}

	override send(message: FromPage): void {
		super.send(message);
	}

	async shows(text: string): Promise<void> {
		await this.until(
			() => this.text.includes(text),
			() =>
				`${text}\n--- the screen shows:\n${this.text}\n--- the last message: ${JSON.stringify(this.messages.at(-1))}`,
		);
	}

	async ended(): Promise<string | undefined> {
		const last = () => this.messages.at(-1);
		await this.until(
			() => last()?.end === true,
			() => "the end",
		);
		return last()?.error;
	}
}

/** The `trail` programs this process runs now. */
export const running = (): readonly number[] =>
	execFileSync("ps", ["-A", "-o", "pid=,ppid=,comm="], { encoding: "utf8" })
		.split("\n")
		.map((line) => line.trim().split(/\s+/))
		.filter(([, parent, command]) => parent === String(process.pid) && command === "trail")
		.map(([pid]) => Number(pid));
