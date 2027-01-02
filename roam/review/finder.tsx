import { useMessages } from "@earendil-works/pi-roam/v1/web";
import { type KeyboardEvent, useEffect, useMemo, useRef, useState } from "react";
import type { Outline } from "../trail/review-messages.ts";
import { type Findable, findables, matching } from "./find.ts";
import { messages } from "./messages.ts";
import css from "./review.module.css";

const MOST = 50;

type FinderProps = {
	readonly outline: Outline;
	readonly onPick: (one: Findable) => void;
	readonly onClose: () => void;
};

/** Goes to a changed function or a file by some letters of its name. */
export function Finder({ outline, onPick, onClose }: FinderProps) {
	const { t } = useMessages(messages);
	const [query, setQuery] = useState("");
	const [at, setAt] = useState(0);
	const all = useMemo(() => findables(outline), [outline]);
	const found = useMemo(() => matching(all, query).slice(0, MOST), [all, query]);
	const box = useRef<HTMLInputElement>(null);
	const list = useRef<HTMLDivElement>(null);
	useEffect(() => box.current?.focus(), []);
	useEffect(() => {
		list.current?.children[at]?.scrollIntoView?.({ block: "nearest" });
	}, [at]);
	const press = (event: KeyboardEvent) => {
		const key = event.ctrlKey ? `ctrl+${event.key.toLowerCase()}` : event.key;
		if (event.nativeEvent.isComposing) return;
		if (key === "Escape") onClose();
		else if (key === "Enter") found[at] === undefined ? onClose() : onPick(found[at]);
		else if (key === "ArrowDown" || key === "ctrl+n") setAt(Math.min(at + 1, found.length - 1));
		else if (key === "ArrowUp" || key === "ctrl+p") setAt(Math.max(at - 1, 0));
		else return;
		event.preventDefault();
		event.stopPropagation();
	};
	return (
		<search className={css.finder} data-keep="">
			<input
				aria-label={t("find")}
				onChange={({ target }) => {
					setQuery(target.value);
					setAt(0);
				}}
				onKeyDown={press}
				placeholder={t("find")}
				ref={box}
				value={query}
			/>
			<div ref={list}>
				{found.map((one, i) => (
					<button
						aria-current={i === at ? "true" : undefined}
						key={one.key}
						onClick={() => onPick(one)}
						type="button"
					>
						<strong>{one.name}</strong> <span>{one.file}</span>
					</button>
				))}
			</div>
			{found.length === 0 ? <p className={css.quiet}>{t("notFound", query)}</p> : null}
		</search>
	);
}

type SearchBarProps = {
	readonly query: string;
	readonly onQuery: (query: string) => void;
	/** Goes to the first place that has it. */
	readonly onGo: () => void;
	readonly onClose: () => void;
};

/** Looks for text in the file on screen. */
export function SearchBar({ query, onQuery, onGo, onClose }: SearchBarProps) {
	const { t } = useMessages(messages);
	const box = useRef<HTMLInputElement>(null);
	useEffect(() => {
		box.current?.focus();
		box.current?.select();
	}, []);
	return (
		<search className={css.searchBar} data-keep="">
			/
			<input
				aria-label={t("searchFile")}
				onChange={({ target }) => onQuery(target.value)}
				onKeyDown={(event) => {
					if (event.nativeEvent.isComposing || (event.key !== "Enter" && event.key !== "Escape")) return;
					event.preventDefault();
					event.stopPropagation();
					if (event.key === "Enter") onGo();
					else onClose();
				}}
				placeholder={t("searchFile")}
				ref={box}
				value={query}
			/>
		</search>
	);
}
