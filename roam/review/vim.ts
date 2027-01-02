/** Vim's everyday keys for a text box, as internal/tui/vim has them for the terminal. The browser types in insert mode. */
export type Mode = "insert" | "normal" | "visual" | "line";

type Pos = { readonly row: number; readonly col: number };
type Before = { readonly text: string; readonly at: Pos };
type Command = { readonly count: number; readonly op: string; readonly inner: number; readonly g: boolean };
type Motion = { readonly to: Pos; readonly how: "none" | "exclusive" | "inclusive" | "lines" };

const NO_COMMAND: Command = { count: 0, op: "", inner: 0, g: false };
const MAX_COUNT = 999;
/** As much as GitHub takes in a comment; a few counted pastes would otherwise fill the memory. */
const MAX_TEXT = 64 * 1024;

const isBefore = (a: Pos, b: Pos) => a.row < b.row || (a.row === b.row && a.col < b.col);
const between = (low: number, value: number, high: number) => Math.max(low, Math.min(value, high));
const isSpace = (char: string | undefined) => char === undefined || /\s/.test(char);

export class Vim {
	mode: Mode = "insert";
	#lines: string[][] = [[]];
	#at: Pos = { row: 0, col: 0 };
	#want = 0;
	#anchor: Pos = { row: 0, col: 0 };
	#command = NO_COMMAND;
	#register = { text: "", lines: false };
	#change: Before;
	#undo: Before[] = [];
	#redo: Before[] = [];

	constructor(text: string) {
		this.take(text, text.length);
		this.#change = this.#now();
	}

	get text(): string {
		return this.#lines.map((line) => line.join("")).join("\n");
	}

	/** What is covered, from and to as a text area counts: the cursor's character outside insert mode. */
	get selection(): readonly [from: number, to: number] {
		if (this.mode === "insert") return [this.#offset(this.#at), this.#offset(this.#at)];
		if (this.mode === "normal") return [this.#offset(this.#at), this.#offset(this.#next(this.#at))];
		const [from, to] = this.#covered();
		return [this.#offset(from), this.#offset(to)];
	}

	/** What the browser typed or clicked. */
	take(text: string, offset: number): void {
		if (text !== this.text) this.#lines = text.split("\n").map((line) => [...line]);
		const before = text.slice(0, offset).split("\n");
		this.#at = { row: before.length - 1, col: [...before.at(-1)!].length };
		this.#want = this.#at.col;
		if (this.mode !== "insert") this.#clamp();
	}

	/** Starts in normal mode, for text that is already written. */
	edit(): void {
		if (this.mode === "insert" && this.text !== "") this.#leaveInsert();
	}

	/** Puts text on lines of its own under the cursor's, as one change, with the cursor on the `row`th of them. */
	addLines(text: string, row: number): void {
		if (this.mode === "insert") this.#commit();
		this.#command = NO_COMMAND;
		this.mode = "normal";
		this.#begin();
		const first = this.text === "" ? 0 : this.#at.row + 1;
		if (first > 0) this.#at = { row: this.#at.row, col: this.#line().length };
		this.#insert(first > 0 ? `\n${text}` : text);
		this.#commit();
		this.#at = this.#indent(Math.min(first + row, this.#lines.length - 1));
		this.#want = this.#at.col;
	}

	/** Whether the box used the key, as `KeyboardEvent.key` has it with `ctrl+` before. One it doesn't use is the browser's
	 * in insert mode, and the page's in the others. */
	key(name: string): boolean {
		if (this.mode !== "insert") return this.#commandKey(name);
		if (name === "Escape") this.#leaveInsert();
		else if (name === "Enter") {
			this.#insert(
				`\n${this.#line()
					.slice(0, Math.min(this.#indent(this.#at.row).col, this.#at.col))
					.join("")}`,
			);
		} else return false;
		return true;
	}

	#commandKey(name: string): boolean {
		const { count, op, inner, g } = this.#command;
		if (/^\d$/.test(name)) {
			const so = op === "" ? count : inner;
			if (name !== "0" || so > 0) {
				const now = Math.min(so * 10 + Number(name), MAX_COUNT);
				this.#command = op === "" ? { ...this.#command, count: now } : { ...this.#command, inner: now };
				return true;
			}
		}
		if (name === "g" && !g) {
			this.#command = { ...this.#command, g: true };
			return true;
		}
		const typed = this.#command;
		const isTyped = typed !== NO_COMMAND;
		this.#command = NO_COMMAND;
		if (g && name !== "g") return true;
		const key = g ? "gg" : name;
		if (key === "Escape") {
			if (this.mode === "normal") return isTyped;
			this.mode = "normal";
			return true;
		}
		if (this.mode !== "normal") return this.#move(key, typed) || this.#visualKey(key);
		if (op !== "") {
			this.#operate(typed, key);
			return true;
		}
		return this.#move(key, typed) || this.#normalKey(key, typed) || isTyped;
	}

	#move(key: string, command: Command): boolean {
		const { to, how } = this.#motion(key, command);
		if (how === "none") return false;
		this.#at = to;
		if (key === "$" || key === "End") this.#want = Number.POSITIVE_INFINITY;
		else if (how !== "lines" || key === "gg" || key === "G") this.#want = to.col;
		this.#clamp();
		return true;
	}

	#normalKey(key: string, command: Command): boolean {
		const { row, col } = this.#at;
		const line = this.#line();
		const times = timesOf(command);
		switch (key) {
			case "i":
			case "a":
			case "I":
			case "A":
				this.#enterInsert();
				if (key === "a") this.#at = { row, col: Math.min(col + 1, line.length) };
				if (key === "I") this.#at = this.#indent(row);
				if (key === "A") this.#at = { row, col: line.length };
				break;
			case "o":
			case "O": {
				this.#enterInsert();
				const start = line.slice(0, this.#indent(row).col);
				const at = key === "o" ? row + 1 : row;
				this.#lines.splice(at, 0, start);
				this.#at = { row: at, col: start.length };
				break;
			}
			case "v":
			case "V":
				this.mode = key === "v" ? "visual" : "line";
				this.#anchor = this.#at;
				break;
			case "d":
			case "c":
			case "y":
				this.#command = { ...NO_COMMAND, count: command.count, op: key };
				break;
			case "x":
			case "Delete":
				this.#operate({ ...command, op: "d" }, "l");
				break;
			case "D":
			case "C":
				this.#operate({ ...command, op: key.toLowerCase() }, "$");
				break;
			case "p":
			case "P":
				this.#begin();
				this.#put(key === "p", times);
				this.#commit();
				break;
			case "u":
				for (let i = 0; i < times; i++) this.#step(this.#undo, this.#redo);
				break;
			case "ctrl+r":
				for (let i = 0; i < times; i++) this.#step(this.#redo, this.#undo);
				break;
			default:
				return false;
		}
		return true;
	}

	#visualKey(key: string): boolean {
		const mode = key === "v" ? "visual" : "line";
		switch (key) {
			case "v":
			case "V":
				this.mode = this.mode === mode ? "normal" : mode;
				return true;
			case "y":
			case "d":
			case "x":
			case "c": {
				const [from, to] = this.#covered();
				const lines = this.mode === "line";
				this.mode = "normal";
				this.#apply(key === "x" ? "d" : key, from, to, lines);
				return true;
			}
		}
		return false;
	}

	#covered(): readonly [from: Pos, to: Pos] {
		const [from, to] = isBefore(this.#at, this.#anchor) ? [this.#at, this.#anchor] : [this.#anchor, this.#at];
		if (this.mode === "line") return [{ row: from.row, col: 0 }, this.#endOf(to.row)];
		return [from, this.#next(to)];
	}

	#operate(command: Command, key: string): void {
		const from = this.#at;
		const { op } = command;
		if (key === op) {
			const last = Math.min(from.row + timesOf(command) - 1, this.#lines.length - 1);
			this.#apply(op, { row: from.row, col: 0 }, this.#endOf(last), true);
			return;
		}
		let { to, how } = this.#motion(key, command);
		if (op === "c" && key === "w" && !isSpace(this.#line()[from.col])) {
			// cw on a word leaves the space after it, as Vim does.
			to = this.#wordRun(from);
			how = "inclusive";
			for (let i = 1; i < timesOf(command); i++) to = this.#wordEnd(to);
		}
		if (how === "none") return;
		if (how === "lines") {
			if (to.row === from.row && /^(j|k|ArrowUp|ArrowDown)$/.test(key)) return;
			const [a, b] = [Math.min(from.row, to.row), Math.max(from.row, to.row)];
			this.#apply(op, { row: a, col: 0 }, this.#endOf(b), true);
			return;
		}
		if (how === "inclusive") to = this.#next(to);
		else if (key === "w" && to.row > from.row && to.col <= this.#indent(to.row).col) {
			// The last word of a line doesn't take the line break with it.
			to = this.#endOf(to.row - 1);
		}
		if (isBefore(to, from)) this.#apply(op, to, from, false);
		else this.#apply(op, from, to, false);
	}

	#apply(op: string, from: Pos, to: Pos, lines: boolean): void {
		const isNothing = from.row === to.row && from.col === to.col;
		if (isNothing && !lines && op !== "c") return;
		if (!isNothing || lines) this.#register = { text: this.#slice(from, to), lines };
		if (op === "y") this.#at = lines ? { row: from.row, col: this.#at.col } : from;
		else if (op === "c") {
			this.#enterInsert();
			this.#remove(from, to);
		} else {
			this.#begin();
			if (lines) {
				this.#lines.splice(from.row, to.row - from.row + 1);
				if (this.#lines.length === 0) this.#lines = [[]];
				this.#at = this.#indent(Math.min(from.row, this.#lines.length - 1));
			} else this.#remove(from, to);
			this.#commit();
		}
		if (this.mode !== "insert") this.#clamp();
		this.#want = this.#at.col;
	}

	#put(after: boolean, asked: number): void {
		const { text, lines } = this.#register;
		if (text === "" && !lines) return;
		const times = Math.min(asked, Math.floor((MAX_TEXT - this.text.length) / (text.length + 1)));
		if (times < 1) return;
		if (lines) {
			const row = this.#at.row + (after ? 1 : 0);
			const added = Array.from({ length: times }, () => text.split("\n").map((line) => [...line])).flat();
			this.#lines.splice(row, 0, ...added);
			this.#at = this.#indent(row);
		} else {
			const start = after ? this.#next(this.#at) : this.#at;
			this.#at = start;
			this.#insert(text.repeat(times));
			this.#at = text.includes("\n") ? start : { row: this.#at.row, col: this.#at.col - 1 };
			this.#clamp();
		}
		this.#want = this.#at.col;
	}

	/** Where a key takes the cursor: it may be one past a line's end, which only operators want. */
	#motion(key: string, command: Command): Motion {
		const times = timesOf(command);
		const { row, col } = this.#at;
		const last = this.#lines.length - 1;
		const again = (step: (at: Pos) => Pos) => {
			let at = this.#at;
			for (let i = 0; i < times; i++) at = step(at);
			return at;
		};
		switch (key) {
			case "h":
			case "ArrowLeft":
			case "Backspace":
				return { to: { row, col: Math.max(col - times, 0) }, how: "exclusive" };
			case "l":
			case "ArrowRight":
			case " ":
				return { to: { row, col: Math.min(col + times, this.#line().length) }, how: "exclusive" };
			case "0":
			case "Home":
				return { to: { row, col: 0 }, how: "exclusive" };
			case "^":
				return { to: this.#indent(row), how: "exclusive" };
			case "$":
			case "End": {
				const to = this.#endOf(Math.min(row + times - 1, last));
				return { to: { row: to.row, col: Math.max(to.col - 1, 0) }, how: "inclusive" };
			}
			case "w":
				return { to: again((at) => this.#wordForward(at)), how: "exclusive" };
			case "b":
				return { to: again((at) => this.#wordBack(at)), how: "exclusive" };
			case "e":
				return { to: again((at) => this.#wordEnd(at)), how: "inclusive" };
			case "j":
			case "ArrowDown":
				return { to: { row: Math.min(row + times, last), col: this.#want }, how: "lines" };
			case "k":
			case "ArrowUp":
				return { to: { row: Math.max(row - times, 0), col: this.#want }, how: "lines" };
			case "gg":
				return { to: this.#indent(Math.min(times - 1, last)), how: "lines" };
			case "G": {
				const isCounted = command.count > 0 || command.inner > 0;
				return { to: this.#indent(isCounted ? Math.min(times - 1, last) : last), how: "lines" };
			}
		}
		return { to: this.#at, how: "none" };
	}

	/** What kind of word a character is part of. Past a line's end is space. */
	#class({ row, col }: Pos): "space" | "word" | "punctuation" {
		const char = this.#lines[row]![col];
		if (isSpace(char)) return "space";
		return /[\p{L}\p{N}\p{M}_]/u.test(char!) ? "word" : "punctuation";
	}

	/** The start of the next word. An empty line is a word. */
	#wordForward({ row, col }: Pos): Pos {
		const kind = this.#class({ row, col });
		if (kind !== "space") while (this.#class({ row, col }) === kind) col++;
		while (this.#class({ row, col }) === "space") {
			if (col < this.#lines[row]!.length) {
				col++;
				continue;
			}
			if (row === this.#lines.length - 1) break;
			row++;
			col = 0;
			if (this.#lines[row]!.length === 0) break;
		}
		return { row, col };
	}

	#wordBack({ row, col }: Pos): Pos {
		do {
			if (col === 0) {
				if (row === 0) return { row, col };
				row--;
				col = this.#lines[row]!.length;
				if (col === 0) return { row, col };
			}
			col--;
		} while (this.#class({ row, col }) === "space");
		while (col > 0 && this.#class({ row, col: col - 1 }) === this.#class({ row, col })) col--;
		return { row, col };
	}

	#wordEnd({ row, col }: Pos): Pos {
		col++;
		while (this.#class({ row, col }) === "space") {
			if (col < this.#lines[row]!.length) {
				col++;
				continue;
			}
			if (row === this.#lines.length - 1) return { row, col: Math.max(this.#lines[row]!.length - 1, 0) };
			row++;
			col = 0;
		}
		return this.#wordRun({ row, col });
	}

	#wordRun({ row, col }: Pos): Pos {
		const kind = this.#class({ row, col });
		while (this.#class({ row, col: col + 1 }) === kind) col++;
		return { row, col };
	}

	#line = () => this.#lines[this.#at.row]!;
	#endOf = (row: number): Pos => ({ row, col: this.#lines[row]!.length });
	#next = ({ row, col }: Pos): Pos => ({ row, col: Math.min(col + 1, this.#lines[row]!.length) });
	#now = (): Before => ({ text: this.text, at: this.#at });

	#indent(row: number): Pos {
		const col = this.#lines[row]!.findIndex((char) => !isSpace(char));
		return { row, col: Math.max(col, 0) };
	}

	#offset({ row, col }: Pos): number {
		const before = this.#lines.slice(0, row).reduce((length, line) => length + line.join("").length + 1, 0);
		return before + this.#lines[row]!.slice(0, col).join("").length;
	}

	#insert(text: string): void {
		const { row, col } = this.#at;
		const rows = text.split("\n").map((line) => [...line]);
		const tail = this.#line().slice(col);
		rows[0] = [...this.#line().slice(0, col), ...rows[0]!];
		this.#at = { row: row + rows.length - 1, col: rows.at(-1)!.length };
		rows[rows.length - 1] = [...rows.at(-1)!, ...tail];
		this.#lines.splice(row, 1, ...rows);
		this.#want = this.#at.col;
	}

	#slice(from: Pos, to: Pos): string {
		return this.text.slice(this.#offset(from), this.#offset(to));
	}

	#remove(from: Pos, to: Pos): void {
		const joined = [...this.#lines[from.row]!.slice(0, from.col), ...this.#lines[to.row]!.slice(to.col)];
		this.#lines.splice(from.row, to.row - from.row + 1, joined);
		this.#at = from;
	}

	#enterInsert(): void {
		this.#begin();
		this.mode = "insert";
	}

	#leaveInsert(): void {
		this.#commit();
		this.mode = "normal";
		this.#at = { row: this.#at.row, col: Math.max(this.#at.col - 1, 0) };
		this.#want = this.#at.col;
	}

	#begin(): void {
		this.#change = this.#now();
	}

	#commit(): void {
		if (this.#change.text === this.text) return;
		this.#undo.push(this.#change);
		this.#redo = [];
	}

	#step(from: Before[], to: Before[]): void {
		const last = from.pop();
		if (last === undefined) return;
		to.push({ text: this.text, at: last.at });
		this.#lines = last.text.split("\n").map((line) => [...line]);
		this.#at = last.at;
		this.#clamp();
	}

	/** Keeps the cursor on a character, as every mode but insert does. */
	#clamp(): void {
		const row = between(0, this.#at.row, this.#lines.length - 1);
		this.#at = { row, col: Math.max(0, Math.min(this.#at.col, this.#lines[row]!.length - 1)) };
	}
}

const timesOf = ({ count, inner }: Command) => Math.min(Math.max(count, 1) * Math.max(inner, 1), MAX_COUNT);
