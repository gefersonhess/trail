import { type Held, useAction, useMessages } from "@earendil-works/pi-roam/v1/web";
import { type FormEvent, useState } from "react";
import { messages } from "./messages.ts";
import type { Host, MyTrail } from "./own.ts";
import css from "./trail.module.css";

/** A person's GitHub tokens, one per host: saved, replaced or removed, and never shown. */
export function TokenForm({ mine, hosts }: { readonly mine: Held<typeof MyTrail>; readonly hosts: readonly Host[] }) {
	const { t } = useMessages(messages);
	return (
		<div className={css.tokens}>
			<p>{t("tokensHint")}</p>
			{hosts.map((host) => (
				<HostToken host={host} key={host.host} mine={mine} />
			))}
			<p className={css.quiet}>{t("restarts")}</p>
		</div>
	);
}

/** The person's token for one host. */
export function HostToken({
	mine,
	host: { host, saved },
}: {
	readonly mine: Held<typeof MyTrail>;
	readonly host: Host;
}) {
	const { t } = useMessages(messages);
	const action = useAction(mine);
	const [token, setToken] = useState("");
	const save = (event: FormEvent) => {
		event.preventDefault();
		void action
			.run((ctx) => mine.plain.saveToken({ host, token }, ctx))
			.then((done) => {
				if (done.kind === "done") setToken("");
			});
	};
	const page =
		host === "github.com"
			? "https://github.com/settings/personal-access-tokens/new"
			: `https://${host}/settings/tokens`;
	return (
		<form className={css.token} onSubmit={save}>
			<label>
				{t("tokenFor", host)}
				<input
					autoComplete="off"
					onChange={(event) => setToken(event.target.value)}
					required
					type="password"
					value={token}
				/>
			</label>
			<button disabled={action.pending} type="submit">
				{t("save")}
			</button>
			{saved ? (
				<>
					<button
						disabled={action.pending}
						onClick={() => void action.run((ctx) => mine.plain.removeToken({ host }, ctx))}
						type="button"
					>
						{t("remove")}
					</button>
					<span className={css.quiet}>{t("tokenSaved", host)}</span>
				</>
			) : (
				<a href={page} rel="noreferrer" target="_blank">
					{t("createToken")}
				</a>
			)}
			{action.error === undefined ? null : <p role="alert">{action.error}</p>}
		</form>
	);
}
