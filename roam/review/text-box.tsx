import { type KeyboardEvent, type Ref, useEffect, useImperativeHandle, useLayoutEffect, useRef, useState } from "react";
import css from "./review.module.css";
import { type Mode, Vim } from "./vim.ts";

export type TextBoxHandle = {
	readonly focus: () => void;
	/** Puts text on lines of its own, with the cursor on the `row`th of them. */
	readonly addLines: (text: string, row: number) => void;
};
export type TextBoxProps = {
	readonly label: string;
	readonly placeholder?: string;
	readonly text: string;
	readonly onText: (text: string) => void;
	/** Takes a key before the box does, and says whether it did. */
	readonly onKey?: (name: string) => boolean;
	/** `q` or escape where the box has no more use for it. */
	readonly onClose: () => void;
	/** Takes the keys as soon as it shows. */
	readonly focus?: boolean;
	/** Types on after a text that only starts what the person will write. */
	readonly started?: boolean;
	readonly ref?: Ref<TextBoxHandle>;
};

const MAX_ROWS = 12;

/** A text box with Vim's modes, as every box of Trail has. */
export function TextBox({
	label,
	placeholder,
	text,
	onText,
	onKey,
	onClose,
	focus = false,
	started = false,
	ref,
}: TextBoxProps) {
	const [vim] = useState(() => {
		const editor = new Vim(text);
		if (!started) editor.edit();
		return editor;
	});
	const [mode, setMode] = useState<Mode>(vim.mode);
	const [moves, setMoves] = useState(0);
	const box = useRef<HTMLTextAreaElement>(null);
	const showVim = () => {
		setMode(vim.mode);
		setMoves(moves + 1);
		if (vim.text !== text) onText(vim.text);
	};
	useLayoutEffect(() => {
		void moves;
		const [from, to] = vim.selection;
		// Selecting would take the focus in Safari.
		if (document.activeElement === box.current) box.current?.setSelectionRange(from, to);
	}, [vim, moves]);
	useImperativeHandle(ref, () => ({
		focus: () => box.current?.focus(),
		addLines: (lines, row) => {
			vim.addLines(lines, row);
			showVim();
			box.current?.focus();
		},
	}));
	useEffect(() => {
		if (focus) box.current?.focus({ preventScroll: true });
	}, [focus]);
	const press = (event: KeyboardEvent) => {
		if (event.nativeEvent.isComposing || event.metaKey || event.altKey) return;
		const name = event.ctrlKey ? `ctrl+${event.key.toLowerCase()}` : event.key;
		const { selectionStart, selectionEnd } = box.current!;
		// The arrows move in the browser's hands, and a selection is its to type over.
		if (vim.mode === "insert") vim.take(text, selectionEnd);
		if (onKey?.(name) === true) return event.preventDefault();
		if (!(name === "Enter" && selectionStart !== selectionEnd) && vim.key(name)) {
			event.preventDefault();
			return showVim();
		}
		if (vim.mode === "insert" || event.ctrlKey) return;
		if (name === "q" || name === "Escape") {
			event.preventDefault();
			onClose();
		}
	};
	const pointed = () => {
		const { selectionStart, selectionEnd } = box.current!;
		if (selectionStart !== selectionEnd) return;
		vim.take(text, selectionStart);
		if (vim.mode !== "insert") showVim();
	};
	return (
		<div className={css.box} data-mode={mode}>
			<textarea
				aria-label={label}
				onChange={({ target }) => {
					vim.take(target.value, target.selectionStart);
					onText(vim.text);
				}}
				onFocus={() => setMoves(moves + 1)}
				onKeyDown={press}
				onMouseUp={pointed}
				placeholder={placeholder}
				readOnly={mode !== "insert"}
				ref={box}
				rows={Math.min(text.split("\n").length, MAX_ROWS)}
				value={text}
			/>
			{mode === "insert" ? null : <span className={css.mode}>{mode}</span>}
		</div>
	);
}
