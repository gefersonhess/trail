import type { SessionId } from "@earendil-works/pi-roam/v1";
import { type Held, useAction, useMessages } from "@earendil-works/pi-roam/v1/web";
import {
	type KeyboardEvent,
	type MouseEvent,
	useCallback,
	useEffect,
	useEffectEvent,
	useLayoutEffect,
	useRef,
	useState,
} from "react";
import { ChatPanel } from "./chat-panel.tsx";
import { Connection } from "./connection.ts";
import { keyInput, pasteInput } from "./keys.ts";
import { messages } from "./messages.ts";
import type { MyTrail } from "./own.ts";
import { cellsIn, Page } from "./page.tsx";
import type { Chat, FromPage, Mouse, Parts, ToPage } from "./screen-messages.ts";
import { show } from "./suggestions.ts";
import css from "./trail.module.css";

const APPLE = /Mac|iPhone|iPad/.test(navigator.platform);
const WHEEL_STEP_PX = 40;
const PROBE = "0123456789";

/** What trail.module.css colours the probe on a light page. */
const LIGHT = "rgb(255, 255, 255)";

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

/** One screen of Trail: draws the pages the app sends, and sends it the keys and the mouse. */
export function Screen({ mine, tab, session, onAgain }: ScreenProps) {
	const { t } = useMessages(messages);
	const action = useAction(mine);
	const [parts, setParts] = useState<Partial<Parts>>({});
	const [status, setStatus] = useState<Status>({ kind: "connecting" });
	const [chat, setChat] = useKeptChat(session);
	const box = useRef<HTMLDivElement>(null);
	const probe = useRef<HTMLSpanElement>(null);
	const field = useRef<HTMLTextAreaElement>(null);
	const size = useRef<Size | undefined>(undefined);
	const light = useRef(false);
	const connection = useRef<Connection<FromPage, ToPage> | undefined>(undefined);
	const send = useCallback((message: FromPage) => connection.current?.send(message), []);
	const type = useCallback(
		(input: string | undefined) => {
			if (input !== undefined && input !== "") send({ input });
		},
		[send],
	);

	const receive = useEffectEvent((message: ToPage) => {
		const { page } = message;
		if (page !== undefined) {
			setParts((now) => ({ ...now, ...page }));
			setStatus((now) => (now.kind === "live" ? now : { kind: "live" }));
		}
		if (message.copy !== undefined) void navigator.clipboard?.writeText(message.copy);
		if (message.open !== undefined && /^https?:\/\//.test(message.open)) {
			window.open(message.open, "_blank", "noopener,noreferrer");
		}
		if (message.chat !== undefined) setChat(message.chat);
		if (message.end === true) {
			setStatus({ kind: "ended", ...(message.error === undefined ? {} : { error: message.error }) });
		}
	});
	const connect = useEffectEvent(
		() =>
			new Connection<FromPage, ToPage>(
				(ctx) => mine.plain.screen({ tab, ...(session === undefined ? {} : { session }) }, ctx),
				action.overlap,
				{
					onOpen: () => {
						if (size.current !== undefined) {
							send({ size: [...size.current], ...(chat === undefined ? {} : { chat: chat.session }) });
						}
						send({ light: light.current });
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
		field.current?.focus({ preventScroll: true });
		return () => made.stop();
	}, []);

	const { suggestions } = parts;
	useEffect(() => {
		if (suggestions === undefined || status.kind !== "live") return;
		const beside = [session, chat?.session].filter((one) => one !== undefined);
		for (const one of beside) {
			show(one, {
				suggestions,
				send: (message) => {
					send(message);
					if (message.finding?.do === "edit") field.current?.focus({ preventScroll: true });
				},
			});
		}
		return () => {
			for (const one of beside) show(one, undefined);
		};
	}, [session, chat?.session, suggestions, status.kind, send]);

	useLayoutEffect(() => {
		const element = box.current;
		if (element === null) return;
		const measure = () => {
			const cell = probe.current?.getBoundingClientRect();
			if (cell === undefined || cell.width === 0) return;
			const next = cellsIn(element.clientWidth, element.clientHeight, cell.width / PROBE.length);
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

	useLayoutEffect(() => {
		const look = () => {
			const now = probe.current !== null && getComputedStyle(probe.current).color === LIGHT;
			if (now === light.current) return;
			light.current = now;
			send({ light: now });
		};
		look();
		const device = matchMedia("(prefers-color-scheme: dark)");
		const chosen = new MutationObserver(look);
		chosen.observe(document.documentElement, { attributes: true, attributeFilter: ["data-color-scheme"] });
		device.addEventListener("change", look);
		return () => {
			chosen.disconnect();
			device.removeEventListener("change", look);
		};
	}, [send]);

	const under = (event: { readonly target: EventTarget | null; readonly clientX: number }): Omit<Mouse, "did"> => {
		const element = event.target instanceof Element ? event.target : box.current!;
		const place = (name: string) => element.closest<HTMLElement>(`[data-${name}]`);
		const number = (from: HTMLElement | null, name: string) => Number(from?.dataset[name] ?? -1);
		const row = place("row");
		const inside = row === null ? null : (element.closest<HTMLElement>("[data-half]") ?? row);
		const width = probe.current!.getBoundingClientRect().width / PROBE.length;
		const from =
			inside === null
				? 0
				: inside.getBoundingClientRect().left + Number.parseFloat(getComputedStyle(inside).paddingLeft);
		const before =
			inside === row || row === null
				? 0
				: (inside!.getBoundingClientRect().left - row.getBoundingClientRect().left) / width;
		return {
			box: number(place("box"), "box"),
			row: number(row, "row"),
			cell: Math.min(Math.max(Math.floor(before + (event.clientX - from) / width), 0), 1000),
		};
	};
	const dragged = useRef<string | undefined>(undefined);
	const [dragging, setDragging] = useState(false);
	const wheeled = useRef(0);
	// Shift leaves the mouse to the browser, so any text can be selected.
	const press = (event: MouseEvent) => {
		if (event.button !== 0 || event.shiftKey) return;
		event.preventDefault();
		field.current?.focus({ preventScroll: true });
		const element = event.target as Element;
		if (element.closest("button") !== null) return;
		const tabbed = element.closest<HTMLElement>("[data-tab]");
		if (tabbed !== null) {
			send({ mouse: { did: "press", tab: Number(tabbed.dataset.tab), box: -1, row: -1, cell: 0 } });
			return;
		}
		if (element.closest("[data-notes]") !== null) {
			send({ mouse: { did: "notes", box: -1, row: -1, cell: 0 } });
			return;
		}
		if (element.closest("[data-box]") === null) return;
		const at = under(event);
		dragged.current = `${at.box} ${at.row}`;
		send({ mouse: { did: "press", ...at } });
	};
	const drag = useEffectEvent((event: globalThis.MouseEvent) => {
		if (dragged.current === undefined) return;
		if (event.type === "mouseup") {
			dragged.current = undefined;
			setDragging(false);
			return;
		}
		const at = under(event);
		const row = `${at.box} ${at.row}`;
		if (at.row < 0 || row === dragged.current) return;
		dragged.current = row;
		setDragging(true);
		send({ mouse: { did: "drag", ...at } });
	});
	const wheel = useEffectEvent((event: WheelEvent) => {
		event.preventDefault();
		wheeled.current += event.deltaMode === event.DOM_DELTA_LINE ? event.deltaY * WHEEL_STEP_PX : event.deltaY;
		const steps = Math.trunc(wheeled.current / WHEEL_STEP_PX);
		wheeled.current -= steps * WHEEL_STEP_PX;
		const at = under(event);
		for (let i = 0; i < Math.abs(steps); i++) send({ mouse: { did: steps > 0 ? "down" : "up", ...at } });
	});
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

	const keydown = (event: KeyboardEvent) => {
		if (event.key === "Enter" && (status.kind === "ended" || status.kind === "moved")) {
			event.preventDefault();
			onAgain();
			return;
		}
		// What a composing keyboard types arrives in the field instead.
		if (event.nativeEvent.isComposing || event.key === "Unidentified" || event.key === "Process") return;
		const input = keyInput(event, APPLE);
		if (input === undefined) return;
		type(input);
		event.preventDefault();
		event.stopPropagation();
	};
	const typed = (element: HTMLTextAreaElement) => {
		type(element.value);
		element.value = "";
	};

	const back = () => field.current?.focus({ preventScroll: true });

	return (
		<div className={css.place}>
			<div className={css.beside}>
				{/* biome-ignore lint/a11y/noStaticElementInteractions: every act has a key, which the field takes. */}
				<div className={css.screen} onMouseDown={press} ref={box}>
					<span aria-hidden className={css.probe} ref={probe}>
						{PROBE}
					</span>
					{whole(parts) ? (
						<Page
							dragging={dragging}
							labels={{
								send: t("sendReview"),
								ask: t("askAgent"),
								comment: t("comment"),
								note: t("note"),
								copy: t("copy"),
							}}
							parts={parts}
							type={type}
						/>
					) : null}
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
						<Notice
							status={status}
							onAgain={onAgain}
							again={t(status.kind === "moved" ? "useHere" : "openAgain")}
						/>
					)}
				</div>
				{chat === undefined ? null : (
					<ChatPanel
						chat={chat}
						key={chat.session}
						onBack={back}
						onClose={() => {
							setChat(undefined);
							back();
						}}
					/>
				)}
			</div>
		</div>
	);
}

/** The chat shown beside the screen, kept over a reload of the tab. */
function useKeptChat(session: SessionId | undefined) {
	const key = `gefersonhess.trail.chat/${session ?? ""}`;
	const [chat, setChat] = useState<Chat | undefined>(() => {
		const kept = sessionStorage.getItem(key);
		return kept === null ? undefined : (JSON.parse(kept) as Chat);
	});
	const keep = (now: Chat | undefined) => {
		if (now === undefined) sessionStorage.removeItem(key);
		else sessionStorage.setItem(key, JSON.stringify({ ...now, write: false }));
		setChat(now);
	};
	return [chat, keep] as const;
}

const whole = (parts: Partial<Parts>): parts is Parts =>
	parts.head !== undefined && parts.columns !== undefined && parts.foot !== undefined;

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
