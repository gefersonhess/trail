import { githubTags, type UrlTransform } from "@earendil-works/elanor-markdown/core";
import { MarkdownBlock, type MarkdownImageProps, MarkdownRoot } from "@earendil-works/elanor-markdown/react";
import { useMessages } from "@earendil-works/pi-roam/v1/web";
import {
	createContext,
	type MouseEvent,
	type ReactNode,
	type Ref,
	useContext,
	useEffect,
	useEffectEvent,
	useImperativeHandle,
	useLayoutEffect,
	useRef,
	useState,
} from "react";
import type { Side } from "../trail/review-messages.ts";
import { type Block, pictureOf } from "./blocks.ts";
import type { ReviewClient } from "./client.ts";
import { type Chip, Chips, type CodeHandle } from "./code.tsx";
import { messages } from "./messages.ts";
import css from "./review.module.css";

/** Carries a picture's address to `Picture` as one of the page's own, so that nothing loads it by itself. */
const PICTURE = "/trail-picture?of=";
const addresses: UrlTransform = (url, kind, usual) =>
	kind === "image" ? `${PICTURE}${encodeURIComponent(url)}` : usual;

type From = { readonly client: ReviewClient; readonly path: string; readonly side: Side };
const Source = createContext<From | undefined>(undefined);

/** A picture of the repository. One on another server would tell it who reviews this, so it is only named. */
function Picture({ src, alt, width, height }: MarkdownImageProps) {
	const { t } = useMessages(messages);
	const from = useContext(Source);
	const address = src.startsWith(PICTURE) ? decodeURIComponent(src.slice(PICTURE.length)) : "";
	const of = from === undefined ? { host: "" } : pictureOf(from.path, address);
	const path = "path" in of ? of.path : undefined;
	const [shown, setShown] = useState<{ readonly url?: string; readonly error?: string }>({});
	const { client, side } = from ?? {};
	useEffect(() => {
		if (client === undefined || side === undefined || path === undefined) return;
		let left = false;
		client.picture(path, side).then(
			(url) => left || setShown({ url }),
			(error: Error) => left || setShown({ error: error.message }),
		);
		return () => {
			left = true;
		};
	}, [client, side, path]);
	if (shown.url !== undefined)
		return <img alt={alt} className={css.picture} height={height} src={shown.url} width={width} />;
	return (
		<span className={css.noPicture}>
			▣ {alt} {"host" in of ? t("notLoaded", of.host) : (shown.error ?? t("reading"))}
		</span>
	);
}
const COMPONENTS = { image: Picture };

export type RenderedProps = {
	readonly client: ReviewClient;
	readonly path: string;
	readonly blocks: readonly Block[];
	readonly cursor: number;
	readonly focused: boolean;
	readonly jumped: unknown;
	readonly label: string;
	readonly selected: readonly [first: number, last: number] | undefined;
	readonly chipsOf: (block: Block) => readonly Chip[];
	readonly under: { readonly row: number; readonly what: ReactNode } | undefined;
	readonly onCursor: (block: number) => void;
	readonly onShown: (first: number, last: number) => void;
	readonly ref: Ref<CodeHandle>;
};

/** A Markdown file as it reads. The keys move by what changes as a whole: a paragraph, a list, a table. */
export function Rendered(props: RenderedProps) {
	const { client, path, blocks, cursor, focused, jumped, label, selected, chipsOf, under, onCursor } = props;
	const box = useRef<HTMLElement>(null);
	const at = (i: number) => box.current?.querySelector<HTMLElement>(`[data-block="${i}"]`) ?? undefined;
	const shown = (): readonly [number, number] => {
		const view = box.current?.getBoundingClientRect();
		const all = blocks.flatMap((_, i) => {
			const rect = at(i)?.getBoundingClientRect();
			return view !== undefined && rect !== undefined && rect.bottom > view.top && rect.top < view.bottom ? [i] : [];
		});
		return [all[0] ?? cursor, all.at(-1) ?? cursor];
	};
	useImperativeHandle(props.ref, () => ({
		shown,
		center: (row) => at(row)?.scrollIntoView?.({ block: "center" }),
		below: (row) => {
			const view = box.current?.getBoundingClientRect();
			const rect = at(row)?.getBoundingClientRect();
			const height = view?.height ?? 0;
			return { end: Math.min((rect?.bottom ?? 0) - (view?.top ?? 0), height), row: 0, height, left: 0 };
		},
	}));
	const told = useEffectEvent(() => props.onShown(...shown()));
	useLayoutEffect(() => {
		void jumped;
		box.current?.querySelector(`[data-block="${cursor}"]`)?.scrollIntoView?.({ block: "nearest" });
	}, [cursor, jumped]);
	useEffect(() => {
		void blocks;
		told();
	}, [blocks]);
	const press = ({ target }: MouseEvent) => {
		const on = target as Element;
		if (on.closest("button, a, summary, [data-keep]") !== null) return;
		const row = on.closest<HTMLElement>("[data-block]");
		if (row !== null) onCursor(Number(row.dataset.block));
	};
	const row = (one: Block, i: number) => (
		<div key={`${one.side} ${one.from}`}>
			<div
				className={css.block}
				data-block={i}
				data-cursor={i === cursor && focused ? "" : undefined}
				data-kind={one.kind}
				data-selected={selected !== undefined && i >= selected[0] && i <= selected[1] ? "" : undefined}
			>
				<span className={css.number}>{one.from}</span>
				<div className={css.prose}>
					<Source value={{ client, path, side: one.side }}>
						<MarkdownBlock block={one.block} />
					</Source>
				</div>
				<Chips of={chipsOf(one)} />
			</div>
			{under?.row === i ? (
				<div className={css.underBlock} data-keep="">
					{under.what}
				</div>
			) : null}
		</div>
	);
	return (
		// biome-ignore lint/a11y/useKeyWithClickEvents: the review's keys move through it.
		<section aria-label={label} className={css.rendered} onClick={press} onScroll={told} ref={box}>
			<MarkdownRoot allowedTags={githubTags} components={COMPONENTS} urlTransform={addresses}>
				{blocks.map(row)}
			</MarkdownRoot>
		</section>
	);
}
