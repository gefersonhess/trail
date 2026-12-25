import type { SessionId } from "@earendil-works/pi-roam/v1";
import { type Held, useAction, useMessages } from "@earendil-works/pi-roam/v1/web";
import {
	type KeyboardEvent,
	type MouseEvent,
	memo,
	type TouchEvent,
	useCallback,
	useEffect,
	useEffectEvent,
	useLayoutEffect,
	useRef,
	useState,
} from "react";
import { ScreenConnection } from "./connection.ts";
import { type Key, keyInput, mouseInput, pasteInput } from "./keys.ts";
import { messages } from "./messages.ts";
import type { MyTrail } from "./own.ts";
import type { FromPage, Stretch, ToPage } from "./screen-messages.ts";
import { cssOf } from "./sgr.ts";
import css from "./trail.module.css";

const APPLE = /Mac|iPhone|iPad/.test(navigator.platform);
const onTouch = () => window.matchMedia("(pointer: coarse)").matches;
const WHEEL_STEP_PX = 40;

type Size = readonly [columns: number, rows: number];
type Status = { readonly kind: "connecting" | "live" | "moved" } | { readonly kind: "ended"; readonly error?: string };

export type ScreenProps = {
	readonly mine: Held<typeof MyTrail>;
	readonly tab: string;
	/** The session whose chat it is beside. */
	readonly session?: SessionId | undefined;
	/** Starts the screen anew, once the app has ended or moved to another tab. */
	readonly onAgain: () => void;
};

/** Trail's terminal app, drawn as rows of text. Everything that knows it is a terminal is here. */
export function Screen({ mine, tab, session, onAgain }: ScreenProps) {
	const { t } = useMessages(messages);
	const action = useAction(mine);
	const [rows, setRows] = useState<readonly (readonly Stretch[])[]>([]);
	const [status, setStatus] = useState<Status>({ kind: "connecting" });
	const box = useRef<HTMLDivElement>(null);
	const probe = useRef<HTMLSpanElement>(null);
	const field = useRef<HTMLTextAreaElement>(null);
	const size = useRef<Size | undefined>(undefined);
	const connection = useRef<ScreenConnection | undefined>(undefined);
	const send = useCallback((message: FromPage) => connection.current?.send(message), []);
	const type = (input: string | undefined) => {
		if (input !== undefined && input !== "") send({ input });
	};

	const receive = useEffectEvent((message: ToPage) => {
		const { rows: changed, height } = message;
		if (changed !== undefined || height !== undefined) {
			setRows((now) => Array.from({ length: height ?? now.length }, (_, i) => changed?.[String(i)] ?? now[i] ?? []));
			setStatus((now) => (now.kind === "live" ? now : { kind: "live" }));
		}
		if (message.copy !== undefined) void navigator.clipboard?.writeText(message.copy);
		if (message.open !== undefined && /^https?:\/\//.test(message.open)) {
			window.open(message.open, "_blank", "noopener,noreferrer");
		}
		if (message.end === true) {
			setStatus({ kind: "ended", ...(message.error === undefined ? {} : { error: message.error }) });
		}
	});
	const connect = useEffectEvent(
		() =>
			new ScreenConnection(
				(ctx) => mine.plain.screen({ tab, ...(session === undefined ? {} : { session }) }, ctx),
				action.overlap,
				{
					onOpen: () => {
						if (size.current !== undefined) send({ size: [...size.current] });
					},
					onMessage: receive,
					onMoved: () => setStatus({ kind: "moved" }),
					onLost: () => setStatus({ kind: "connecting" }),
				},
			),
	);
	useEffect(() => {
		const made = connect();
		connection.current = made;
		made.start();
		if (!onTouch()) field.current?.focus({ preventScroll: true });
		return () => made.stop();
	}, []);

	useLayoutEffect(() => {
		const element = box.current;
		if (element === null) return;
		const measure = () => {
			const cell = probe.current?.getBoundingClientRect();
			if (cell === undefined || cell.width === 0) return;
			const next: Size = [
				Math.max(20, Math.floor(element.clientWidth / (cell.width / PROBE.length))),
				Math.max(5, Math.floor(element.clientHeight / cell.height)),
			];
			if (size.current?.[0] === next[0] && size.current[1] === next[1]) return;
			size.current = next;
			send({ size: [...next] });
		};
		measure();
		const watched = new ResizeObserver(measure);
		watched.observe(element);
		// The cell's own size changes when the stylesheet or a font comes in after the first measure.
		if (probe.current !== null) watched.observe(probe.current);
		return () => watched.disconnect();
	}, [send]);

	const cellAt = (event: { readonly clientX: number; readonly clientY: number }): readonly [number, number] => {
		const at = box.current!.getBoundingClientRect();
		const cell = probe.current!.getBoundingClientRect();
		const [columns, lines] = size.current ?? [1, 1];
		const within = (value: number, limit: number) => Math.min(Math.max(Math.floor(value), 0), limit - 1);
		return [
			within((event.clientX - at.left) / (cell.width / PROBE.length), columns),
			within((event.clientY - at.top) / cell.height, lines),
		];
	};
	const dragged = useRef<string | undefined>(undefined);
	const wheeled = useRef(0);
	// Shift leaves the mouse to the browser, so text can be selected as in a terminal.
	const press = (event: MouseEvent) => {
		if (event.button !== 0 || event.shiftKey) return;
		event.preventDefault();
		// The focus opens a phone's keyboard, which its own button is for.
		if (!onTouch()) field.current?.focus({ preventScroll: true });
		const [column, row] = cellAt(event);
		dragged.current = `${column} ${row}`;
		type(mouseInput("press", column, row));
	};
	const drag = useEffectEvent((event: globalThis.MouseEvent) => {
		if (dragged.current === undefined) return;
		const [column, row] = cellAt(event);
		const cell = `${column} ${row}`;
		if (event.type === "mouseup") {
			dragged.current = undefined;
			type(mouseInput("release", column, row));
		} else if (cell !== dragged.current) {
			dragged.current = cell;
			type(mouseInput("move", column, row));
		}
	});
	const scroll = (event: { readonly clientX: number; readonly clientY: number }, pixels: number) => {
		wheeled.current += pixels;
		const steps = Math.trunc(wheeled.current / WHEEL_STEP_PX);
		wheeled.current -= steps * WHEEL_STEP_PX;
		const [column, row] = cellAt(event);
		type(mouseInput(steps > 0 ? "wheelDown" : "wheelUp", column, row).repeat(Math.abs(steps)));
	};
	const wheel = useEffectEvent((event: WheelEvent) => {
		event.preventDefault();
		scroll(event, event.deltaMode === event.DOM_DELTA_LINE ? event.deltaY * WHEEL_STEP_PX : event.deltaY);
	});
	const finger = useRef<number | undefined>(undefined);
	const swipe = (event: TouchEvent) => {
		const touch = event.touches.item(0) ?? undefined;
		if (touch !== undefined && finger.current !== undefined) scroll(touch, finger.current - touch.clientY);
		finger.current = touch?.clientY;
	};
	useEffect(() => {
		const element = box.current!;
		const move = (event: globalThis.MouseEvent) => drag(event);
		const turn = (event: WheelEvent) => wheel(event);
		window.addEventListener("mousemove", move);
		window.addEventListener("mouseup", move);
		// React's own wheel listener is passive, and could not keep the page from scrolling.
		element.addEventListener("wheel", turn, { passive: false });
		return () => {
			window.removeEventListener("mousemove", move);
			window.removeEventListener("mouseup", move);
			element.removeEventListener("wheel", turn);
		};
	}, []);

	const [ctrl, setCtrl] = useState(false);
	const pressKey = (key: Key): boolean => {
		const input = keyInput(ctrl ? { ...key, ctrlKey: true } : key, APPLE);
		if (input === undefined) return false;
		setCtrl(false);
		type(input);
		return true;
	};
	const keydown = (event: KeyboardEvent) => {
		// What an on-screen or composing keyboard types arrives in the field instead.
		if (event.key === "Enter" && (status.kind === "ended" || status.kind === "moved")) {
			event.preventDefault();
			onAgain();
			return;
		}
		if (event.nativeEvent.isComposing || event.key === "Unidentified" || event.key === "Process") return;
		if (!pressKey(event)) return;
		event.preventDefault();
		event.stopPropagation();
	};
	const typed = (element: HTMLTextAreaElement) => {
		if (element.value === "") return;
		if (ctrl) pressKey({ key: element.value });
		else type(element.value);
		element.value = "";
	};

	return (
		<div className={css.screen}>
			<div
				className={css.box}
				ref={box}
				onMouseDown={press}
				onTouchStart={swipe}
				onTouchMove={swipe}
				onTouchEnd={swipe}
				role="application"
				aria-label={t("screen")}
			>
				<span aria-hidden className={css.probe} ref={probe}>
					{PROBE}
				</span>
				<div className={css.rows} data-trail-rows>
					{rows.map((row, i) => (
						// biome-ignore lint/suspicious/noArrayIndexKey: a row is its place on the screen.
						<Row key={i} row={row} />
					))}
				</div>
				<textarea
					aria-label={t("screen")}
					autoCapitalize="off"
					autoComplete="off"
					autoCorrect="off"
					className={css.field}
					onCompositionEnd={(event) => typed(event.currentTarget)}
					onInput={(event) => {
						if (!(event.nativeEvent as InputEvent).isComposing) typed(event.currentTarget);
					}}
					onKeyDown={keydown}
					onPaste={(event) => {
						event.preventDefault();
						type(pasteInput(event.clipboardData.getData("text/plain")));
					}}
					ref={field}
					spellCheck={false}
				/>
				{status.kind === "live" ? null : (
					<Notice status={status} onAgain={onAgain} again={t(status.kind === "moved" ? "useHere" : "openAgain")} />
				)}
			</div>
			<div className={css.keys}>
				{TOUCH_KEYS.map(({ label, key, glyph }) => (
					<button
						aria-label={t(label)}
						key={label}
						onClick={() => pressKey({ key })}
						onPointerDown={keepFocus}
						type="button"
					>
						{glyph ?? t(label)}
					</button>
				))}
				<button aria-pressed={ctrl} onClick={() => setCtrl(!ctrl)} onPointerDown={keepFocus} type="button">
					{t("keyCtrl")}
				</button>
				<button aria-label={t("keyKeyboard")} onClick={() => field.current?.focus()} type="button">
					⌨
				</button>
			</div>
		</div>
	);
}

const PROBE = "0123456789";

const TOUCH_KEYS = [
	{ label: "keyEsc", key: "Escape", glyph: undefined },
	{ label: "keyTab", key: "Tab", glyph: undefined },
	{ label: "keyLeft", key: "ArrowLeft", glyph: "←" },
	{ label: "keyDown", key: "ArrowDown", glyph: "↓" },
	{ label: "keyUp", key: "ArrowUp", glyph: "↑" },
	{ label: "keyRight", key: "ArrowRight", glyph: "→" },
	{ label: "keyEnter", key: "Enter", glyph: "⏎" },
] as const;

/** A button that takes the focus closes the phone's keyboard. */
const keepFocus = (event: { preventDefault(): void }) => event.preventDefault();

const Row = memo(function Row({ row }: { readonly row: readonly Stretch[] }) {
	return (
		<div className={css.row}>
			{row.map(([text, style, width], i) => (
				<span
					className={width === undefined ? undefined : css.wide}
					// biome-ignore lint/suspicious/noArrayIndexKey: a stretch is its place in the row.
					key={i}
					style={width === undefined ? cssOf(style) : { ...cssOf(style), inlineSize: `${width}ch` }}
				>
					{joined(text)}
				</span>
			))}
		</div>
	);
});

/** Vertical lines reach from row to row, whatever height the font draws them at. */
const joined = (text: string) =>
	/[│┃]/.test(text)
		? text.split(/([│┃])/).map((part, i) =>
				i % 2 === 1 ? (
					// biome-ignore lint/suspicious/noArrayIndexKey: a part is its place in the text.
					<b className={css.line} key={i}>
						{part}
					</b>
				) : (
					part
				),
			)
		: text;

type NoticeProps = { readonly status: Status; readonly again: string; readonly onAgain: () => void };

function Notice({ status, again, onAgain }: NoticeProps) {
	const { t } = useMessages(messages);
	if (status.kind === "connecting") return <p className={css.connecting}>{t("connecting")}</p>;
	const error = status.kind === "ended" ? status.error : undefined;
	return (
		<div className={css.notice} role={error === undefined ? "status" : "alert"}>
			{error === undefined ? <p>{t(status.kind === "moved" ? "moved" : "ended")}</p> : <pre>{error}</pre>}
			<button onClick={onAgain} type="button">
				{again}
			</button>
		</div>
	);
}
