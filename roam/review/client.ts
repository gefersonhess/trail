import type { Context, SessionId } from "@earendil-works/pi-roam/v1";
import type { Action } from "@earendil-works/pi-roam/v1/web";
import { type Linked, PageClient } from "../trail/page-client.ts";
import type {
	Answers,
	CodeLine,
	InChat,
	Outline,
	Place,
	PlaceOfName,
	ReviewParts,
	Settings,
	Side,
} from "../trail/review-messages.ts";
import type { Files, FileView } from "./model.ts";

/** How many files of a review are asked for before anybody opens them. */
const AHEAD = 30;
/** What the name of a file outside the repository starts with. */
export const LIBRARY = "library ";

/** What the page knows of its review. */
export type Known = Linked &
	Partial<ReviewParts> & {
		/** The session of the review's chat, once it was opened. */
		readonly chat?: SessionId;
		readonly files: Files;
	};

/** One review as trail tells it, and what the page asks of it (docs/sessions.md). */
export class ReviewClient extends PageClient<ReviewParts, Answers, Known> {
	#wanted: string | undefined;
	readonly #pictures = new Map<string, Promise<string>>();
	readonly #libraries = new Map<string, FileView>();
	/** What was typed in a box that was closed, or left with its section, by where it stood. */
	readonly typed = new Map<string, string>();

	constructor(address: (ctx: Context) => Promise<{ readonly url: string }>, run: Action["overlap"]) {
		super({ link: "connecting", files: {} }, address, run);
	}

	/** Asks the agent in the review's chat, or only opens the chat. */
	async say(method: "question" | "chat", params: object): Promise<InChat> {
		const answer = await this.ask(method, params);
		if (answer.session !== undefined) this.set({ chat: answer.session as SessionId });
		return answer;
	}

	/** Where the name at a place is declared, with its file to show; undefined when the language server knows none. */
	async declared(place: { path: string; side: Side; line: number; at: number }): Promise<PlaceOfName | undefined> {
		const [found] = (await this.ask("definition", place)).places;
		if (found?.library !== true || found.text === undefined) return found;
		const path = LIBRARY + found.path;
		const lines = found.text.map((t, i): CodeLine => ({ k: "same", o: i + 1, n: i + 1, t, r: i }));
		this.#libraries.set(path, { lines });
		this.set({ files: { ...this.known().files, [path]: { lines } } });
		return { ...found, path };
	}

	/** A picture of the repository, as an address the page can show. */
	picture(path: string, side: Side): Promise<string> {
		const key = `${this.known().outline?.review} ${side} ${path}`;
		const asked =
			this.#pictures.get(key) ??
			this.ask("image", { path, side }).then(({ format, data }) => `data:image/${format};base64,${data}`);
		this.#pictures.set(key, asked);
		return asked;
	}

	/** Has `path` read, when it wasn't, and kept up to date from now on. */
	want(path: string): void {
		this.#wanted = path;
		if (this.known().files[path] === undefined) void this.#read(path);
	}

	mark(hunks: readonly string[], seen: boolean): void {
		const { marks } = this.known();
		const now = new Set(marks?.seen);
		for (const id of hunks) seen ? now.add(id) : now.delete(id);
		this.set({ marks: { ...marks, seen: [...now] } });
		this.#tell("seen", { hunks, seen });
	}

	/** Changes what the person set for every review, here at once. */
	async change(settings: Partial<Settings>): Promise<void> {
		const before = this.known().settings;
		if (before !== undefined) this.set({ settings: { ...before, ...settings } });
		await this.ask("settings", settings);
	}

	keep(place: Place): void {
		this.#tell("place", place);
	}

	/** Asks for something whose answer shows by itself: a mark that isn't kept is said in the review's problems. */
	#tell(method: keyof Answers, params: object): void {
		this.ask(method, params).catch(() => {});
	}

	async #load(path: string): Promise<FileView> {
		const library = this.#libraries.get(path);
		if (library !== undefined) return library;
		try {
			const [read, named] = await Promise.all([this.ask("lines", { path }), this.ask("names", { path })]);
			return { lines: read.lines, engine: read.engine, names: named.names, calls: named.calls };
		} catch (error) {
			return { error: (error as Error).message };
		}
	}

	async #read(path: string): Promise<void> {
		this.set({ files: { ...this.known().files, [path]: {} } });
		const { outline } = this.known();
		const file = await this.#load(path);
		if (this.known().outline === outline) this.set({ files: { ...this.known().files, [path]: file } });
	}

	/** Shows a version of the change once the file on screen is there too, so the page never goes blank. */
	async #show(outline: Outline): Promise<void> {
		const path = this.#wanted;
		const files = this.known().outline !== undefined && path !== undefined ? { [path]: await this.#load(path) } : {};
		this.set({ outline, files });
		for (const file of new Set(outline.stops.slice(0, AHEAD).map(({ file }) => file))) {
			if (this.known().outline !== outline) return;
			if (this.known().files[file] === undefined) await this.#read(file);
		}
	}

	protected override told({ outline, ...rest }: Partial<ReviewParts>): void {
		this.set(rest);
		if (outline !== undefined) void this.#show(outline);
	}
}
