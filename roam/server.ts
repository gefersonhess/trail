import { join } from "node:path";
import {
	allow,
	arr,
	type Context,
	checkValue,
	constant,
	contribute,
	defineFacet,
	deny,
	forbidden,
	invalid,
	map,
	method,
	obj,
	type PiRoamPrincipal,
	str,
} from "@earendil-works/pi-roam/v1";
import { ConfigFiles, configFile, Http, ServerRuntime } from "@earendil-works/pi-roam/v1/server";
import { Secrets, valueUnavailable } from "@earendil-works/pi-roam/v1/server/secrets";
import { SignIns } from "@earendil-works/pi-roam/v1/server/sign-in";
import { messages } from "./messages.ts";
import { hostsOf, programOf, SETTINGS_REPORTER, settingsOf, TrailFile } from "./own.server.ts";
import { MyTrail, TabId } from "./own.ts";
import { trailPlugin } from "./plugin.ts";
import { CLOSE_REFUSED, SCREEN_PATH } from "./screen-messages.ts";
import { Screens } from "./screens.ts";
import { Tokens } from "./tokens.ts";

const SCREENS = trailPlugin.route(SCREEN_PATH);

/** The one place that holds the tokens and runs trail, for every person's `MyTrail`. */
const Everyone = trailPlugin.local("everyone", {
	version: 1,
	params: {},
	members: {
		hosts: arr(str()),
		/** The hosts each person has a token for, never the tokens. */
		saved: map(arr(str())),
		saveToken: method(obj({ person: str(), host: str(), token: str() })),
		removeToken: method(obj({ person: str(), host: str() })),
	},
});

export default defineFacet((host, self) => {
	self.contribute(ConfigFiles, [TrailFile]);
	contribute(host, trailPlugin.id("running"), (own) => void own.get(Everyone, {}));
	host.serve(Everyone, (_params, own) => {
		const runtime = own.registry(ServerRuntime);
		const secrets = own.get(Secrets, {});
		const file = configFile(own, TrailFile);
		const state = own.follow(file.attach);
		own.on(state, ({ value }) => {
			file.report({ generation: value.generation, reporter: SETTINGS_REPORTER, entries: [] });
		});
		const tokens = new Tokens<Context>(join(runtime.value.stateDir, "gefersonhess.trail.tokens.json"), {
			seal: (value, ctx) => secrets.seal({ value }, ctx),
			unseal: async (sealed, ctx) => {
				try {
					return await secrets.unseal({ sealed }, ctx);
				} catch (error) {
					if (valueUnavailable(error)) return undefined;
					throw error;
				}
			},
		});
		const saved = own.writable<Record<string, string[]>>({});
		const read = async () => saved.set(await tokens.saved());
		own.open(read, () => {});
		const screens = own.open(
			async () =>
				new Screens<Context>(
					() => programOf(settingsOf(state.value)),
					async (person, ctx) => {
						const theirs = await tokens.of(person, ctx);
						await read();
						return theirs;
					},
				),
			(running) => running.close(),
		);
		own.contribute(Http, {
			sockets: {
				[`${SCREENS}/:tab`]: async (socket, { params: { tab } }, ctx) => {
					const caller = ctx.principal as PiRoamPrincipal | undefined;
					if (caller?.kind !== "person" || tab === undefined || checkValue(TabId, tab) !== undefined) {
						socket.close(CLOSE_REFUSED, "refused");
						return;
					}
					screens.value.attach(socket, caller.person, tab, ctx);
				},
			},
		});
		return {
			hosts: own.derive([state], ([now]) => [...hostsOf(settingsOf(now))]),
			saved: own.derive([saved], ([now]) => now),
			saveToken: async ({ person, host: name, token }, ctx) => {
				if (!hostsOf(settingsOf(state.value)).includes(name)) {
					throw invalid("args", `trail: ${name} isn't a host of this Pi`, {
						message: messages.message("unknownHost", name),
					});
				}
				await tokens.save(person, name, token.trim(), ctx);
				await read();
				screens.value.restart(person);
				return null;
			},
			removeToken: async ({ person, host: name }) => {
				await tokens.remove(person, name);
				await read();
				screens.value.restart(person);
				return null;
			},
		};
	});
	host.serve(
		MyTrail,
		(_params, _principal, { person }, own) => {
			const everyone = own.get(Everyone, {});
			const signIns = own.get(SignIns, {});
			return {
				hosts: own.derive([everyone.hosts, everyone.saved], ([hosts, saved]) =>
					hosts.map((name) => ({ host: name, saved: saved[person]?.includes(name) ?? false })),
				),
				screen: async ({ tab }, ctx) => {
					const caller = ctx.principal;
					if (caller?.kind !== "person" || caller.signIn === undefined) {
						throw forbidden("trail: a screen needs a sign-in", { message: messages.message("noSignIn") });
					}
					return signIns.urlToken({ signIn: caller.signIn, path: `${SCREENS}/${tab}` }, ctx);
				},
				saveToken: (given, ctx) => everyone.saveToken({ person, ...given }, ctx),
				removeToken: (given, ctx) => everyone.removeToken({ person, ...given }, ctx),
			};
		},
		{
			admit: (_params, principal) =>
				constant(principal.kind === "person" ? allow({ person: principal.person }) : NOT_A_PERSON),
		},
	);
});

const NOT_A_PERSON = deny("trail: only a person has a screen");
