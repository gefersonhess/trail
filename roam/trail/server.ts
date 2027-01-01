import { join } from "node:path";
import {
	allow,
	arr,
	BACKGROUND_CONTEXT,
	type Context,
	type Ctx,
	checkValue,
	constant,
	contribute,
	defineFacet,
	deny,
	forbidden,
	invalid,
	map,
	method,
	nullable,
	obj,
	PersonId,
	type PiRoamPrincipal,
	Request,
	type RequestId,
	SessionId,
	type Static,
	str,
} from "@earendil-works/pi-roam/v1";
import { switchesValue } from "@earendil-works/pi-roam/v1/harness";
import {
	ConfigFiles,
	configFile,
	Http,
	type HttpRequest,
	People,
	ServerRuntime,
	serveRequestTypes,
	type WebSocketHandle,
} from "@earendil-works/pi-roam/v1/server";
import { serveToolSwitches } from "@earendil-works/pi-roam/v1/server/harness";
import { Secrets, valueUnavailable } from "@earendil-works/pi-roam/v1/server/secrets";
import { SignIns } from "@earendil-works/pi-roam/v1/server/sign-in";
import { Alerts } from "./alerts.ts";
import { Chats } from "./chats.ts";
import { discuss, othersRead } from "./discuss.ts";
import { folderOf } from "./folder.ts";
import { KeptFile } from "./kept.ts";
import { messages } from "./messages.ts";
import { hostsOf, isOnePerson, programOf, SETTINGS_REPORTER, settingsOf, TrailFile } from "./own.server.ts";
import {
	MyTrail,
	ReviewsWaiting,
	Said,
	ScreenPlace,
	Suggest,
	TOOL_SWITCHES,
	TrailAgent,
	TrailTools,
	Waiting,
} from "./own.ts";
import { trailPlugin } from "./plugin.ts";
import { PullRequest, REVIEW_PATH } from "./review-messages.ts";
import { addressOf, Reviews, targetOf } from "./reviews.ts";
import { CLOSE_REFUSED, SCREEN_PATH } from "./screen-messages.ts";
import { type AgentAsk, type Place, Screens, type ScreensHost } from "./screens.ts";
import { Tokens } from "./tokens.ts";

const SCREENS = trailPlugin.route(SCREEN_PATH);
const REVIEWS = trailPlugin.route(REVIEW_PATH);

const ToolSwitches = trailPlugin.thingValue(TrailTools, "switches", switchesValue(TOOL_SWITCHES));

/** The one place that holds the tokens and runs trail, for every person's `MyTrail`. */
const Everyone = trailPlugin.local("everyone", {
	version: 1,
	params: {},
	members: {
		hosts: arr(str()),
		/** The hosts each person has a token for, never the tokens. */
		saved: map(arr(str())),
		/** Who has their terminal's sign-in; empty for nobody. */
		terminal: str(),
		/** The sessions each person sent code to. */
		discussedIn: map(arr(SessionId)),
		/** What needs each person. */
		waiting: map(Waiting),
		/** Their open inbox row. */
		rowOf: method(obj({ person: PersonId }), nullable(str())),
		chatOf: method(obj({ person: PersonId, pull: PullRequest }), obj({ session: nullable(SessionId) })),
		saveToken: method(obj({ person: str(), host: str(), token: str() })),
		removeToken: method(obj({ person: str(), host: str() })),
		readReview: method(obj({ session: SessionId }), Said),
		readDiff: method(obj({ session: SessionId, path: str() }), Said),
		suggest: method(obj({ session: SessionId, suggest: Suggest }), Said),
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
		const owner = own.open(
			(context) =>
				runtime.value.host.root(async (root) => {
					const people = await root.get(People, {});
					return (await people.owner({}, root)).person;
				}, context),
			() => {},
		);
		/** Whoever has their terminal's sign-in here; nobody when it is empty. */
		const terminal = () => (isOnePerson(settingsOf(state.value)) ? owner.value : "");
		const discussions = new KeptFile<Record<string, SessionId[]>>(
			join(runtime.value.stateDir, "gefersonhess.trail.sessions.json"),
		);
		const discussedIn = own.writable<Record<string, SessionId[]>>({});
		const chats = new Chats(runtime.value.host, join(runtime.value.stateDir, "gefersonhess.trail.chats.json"));
		const readDiscussions = async () => discussedIn.set((await discussions.read()) as Record<string, SessionId[]>);
		own.open(readDiscussions, () => {});
		const read = async () => saved.set(await tokens.saved());
		own.open(read, () => {});
		const waiting = own.writable<Record<string, Static<typeof Waiting>>>({});
		const alerts = own.open(
			async () => new Alerts(runtime.value.host, join(runtime.value.stateDir, "gefersonhess.trail.alerts.json")),
			(running) => running.close(),
		);
		const signInOf = async (person: string, ctx: Context) => {
			if (person === terminal()) return OWN;
			const theirs = await tokens.of(person, ctx);
			await read();
			return { tokens: theirs };
		};
		/** How what a person says in a review reaches an agent, and who else reads it there. */
		const talking: Pick<ScreensHost<Ctx<PiRoamPrincipal>>, "chat" | "discuss" | "othersRead"> = {
			othersRead: (session, person) =>
				runtime.value.host.root((root) => othersRead(session, person as PersonId, root), BACKGROUND_CONTEXT),
			chat: ({ host: name, repo, number, title }, folder, ctx) => {
				const { principal } = ctx;
				if (principal?.kind !== "person") throw forbidden("trail: only a person has chats");
				return chats.open({ host: name, repo, number }, title, folder, ctx, principal);
			},
			discuss: async (session, said, requestId, ctx) => {
				const answer = await discuss(runtime.value.host, session, said, requestId, ctx);
				const { principal } = ctx;
				if (answer.error !== undefined || answer.othersCanRead === true || principal?.kind !== "person")
					return answer;
				await discussions.change((kept) => ({
					...kept,
					[principal.person]: [...new Set([...(kept[principal.person] ?? []), session])],
				}));
				await readDiscussions();
				return answer;
			},
		};
		const screens = own.open(
			async () =>
				new Screens<Ctx<PiRoamPrincipal>>({
					program: () => programOf(settingsOf(state.value)),
					signInOf,
					followed: () =>
						runtime.value.host.root(async (root) => {
							const mine = terminal();
							const people = Object.entries(await tokens.saved()).filter(
								([person, hosts]) => hosts.length > 0 && person !== mine,
							);
							const others = people.map(async ([person]) => ({ person, tokens: await tokens.of(person, root) }));
							return [...(mine === "" ? [] : [{ person: mine, ...OWN }]), ...(await Promise.all(others))];
						}, BACKGROUND_CONTEXT),
					waiting: (person, { count, first, news }) => {
						waiting.set({ ...waiting.value, [person]: { count, first: [...first] } });
						alerts.value.told(person, { count, first, ...(news === undefined ? {} : { news }) });
					},
					pullOf: (session, person) => chats.pullOf(person as PersonId, session),
					...talking,
					folderOf: (session, ctx) => folderOf(runtime.value.host, session, ctx),
				}),
			(running) => running.close(),
		);
		const reviews = own.open(
			async () =>
				new Reviews<Ctx<PiRoamPrincipal>>({
					...talking,
					chatOf: (person, pull) => chats.of(person as PersonId, pull),
					screens: screens.value,
					signInOf,
					folderOf: (session, ctx) => folderOf(runtime.value.host, session, ctx),
				}),
			(running) => running.close(),
		);
		const attachReview = async (socket: WebSocketHandle, { params }: HttpRequest, connection: Ctx) => {
			const ctx = connection as Ctx<PiRoamPrincipal>;
			const target = targetOf(params.target ?? "");
			if (ctx.principal?.kind !== "person" || target === undefined) {
				socket.close(CLOSE_REFUSED, "refused");
				return;
			}
			reviews.value.attach(socket, ctx.principal.person, params.tab ?? "", target, ctx);
		};
		const restart = (person: string) => {
			screens.value.restart(person);
			reviews.value.restart(person);
		};
		const asked = async (session: SessionId, ask: AgentAsk) => {
			const answer = await reviews.value.ask(session, ask);
			if (answer === undefined) return { text: await screens.value.ask(session, ask) };
			if (answer.error !== undefined) throw invalid("args", `trail: ${answer.error}`);
			return { text: answer.text ?? "" };
		};
		const follow = async () => screens.value.follow();
		own.on(state, follow);
		const attach = async (socket: WebSocketHandle, { params: { tab, session } }: HttpRequest, connection: Ctx) => {
			const ctx = connection as Ctx<PiRoamPrincipal>;
			const caller = ctx.principal;
			const place = { tab, ...(session === undefined ? {} : { session }) };
			if (caller?.kind !== "person" || checkValue(ScreenPlace, place) !== undefined) {
				socket.close(CLOSE_REFUSED, "refused");
				return;
			}
			screens.value.attach(socket, caller.person, place as Place, ctx);
		};
		own.contribute(Http, {
			sockets: {
				[`${SCREENS}/:tab`]: attach,
				[`${SCREENS}/:tab/:session`]: attach,
				[`${REVIEWS}/:tab/:target`]: attachReview,
			},
		});
		return {
			hosts: own.derive([state], ([now]) => [...hostsOf(settingsOf(now))]),
			saved: own.derive([saved], ([now]) => now),
			terminal: own.derive([state], () => terminal()),
			discussedIn: own.derive([discussedIn], ([now]) => now),
			saveToken: async ({ person, host: name, token }, ctx) => {
				if (!hostsOf(settingsOf(state.value)).includes(name)) {
					throw invalid("args", `trail: ${name} isn't a host of this Pi`, {
						message: messages.message("unknownHost", name),
					});
				}
				await tokens.save(person, name, token.trim(), ctx);
				await read();
				restart(person);
				await follow();
				return null;
			},
			removeToken: async ({ person, host: name }) => {
				await tokens.remove(person, name);
				await read();
				restart(person);
				await follow();
				return null;
			},
			waiting: own.derive([waiting], ([now]) => now),
			chatOf: async ({ person, pull }) => ({ session: (await chats.of(person, pull)) ?? null }),
			rowOf: ({ person }) => alerts.value.rowOf(person),
			readReview: ({ session }) => asked(session, { read: true }),
			readDiff: ({ session, path }) => asked(session, { diff: path }),
			suggest: ({ session, suggest }) => asked(session, { suggest }),
		};
	});
	serveRequestTypes(self, [ReviewsWaiting]);
	serveToolSwitches(host, TrailTools, TOOL_SWITCHES, ToolSwitches);
	host.serve(
		TrailAgent,
		(_params, _principal, { session }, own) => {
			const everyone = own.get(Everyone, {});
			return {
				read: (_args, ctx) => everyone.readReview({ session }, ctx),
				diff: ({ path }, ctx) => everyone.readDiff({ session, path }, ctx),
				suggest: (suggest, ctx) => everyone.suggest({ session, suggest }, ctx),
			};
		},
		{
			admit: (_params, principal) =>
				constant(principal.kind === "worker" ? allow({ session: principal.session }) : NOT_AN_AGENT),
		},
	);
	host.serve(
		MyTrail,
		(_params, _principal, { person }, own) => {
			const everyone = own.get(Everyone, {});
			const signIns = own.get(SignIns, {});
			return {
				hosts: own.derive([everyone.hosts, everyone.saved], ([hosts, saved]) =>
					hosts.map((name) => ({ host: name, saved: saved[person]?.includes(name) ?? false })),
				),
				terminal: own.derive([everyone.terminal], ([owner]) => owner === person),
				discussedIn: own.derive([everyone.discussedIn], ([sessions]) => sessions[person] ?? []),
				screen: async ({ tab, session }, ctx) =>
					signIns.urlToken(
						{
							signIn: signInIn(ctx),
							path: [SCREENS, tab, ...(session === undefined ? [] : [session])].join("/"),
						},
						ctx,
					),
				review: async ({ tab, target }, ctx) =>
					signIns.urlToken({ signIn: signInIn(ctx), path: [REVIEWS, tab, addressOf(target)].join("/") }, ctx),
				chatOf: (pull, ctx) => everyone.chatOf({ person, pull }, ctx),
				saveToken: (given, ctx) => everyone.saveToken({ person, ...given }, ctx),
				waiting: own.derive([everyone.waiting], ([now]) => now[person] ?? { count: 0, first: [] }),
				sawReviews: async (ctx) => {
					const request = await everyone.rowOf({ person }, ctx);
					if (request !== null)
						await (await ctx.get(Request, { request: request as RequestId })).answer?.(
							{ answer: { tomorrow: false } },
							ctx,
						);
					return null;
				},
				removeToken: (given, ctx) => everyone.removeToken({ person, ...given }, ctx),
			};
		},
		{
			admit: (_params, principal) =>
				constant(principal.kind === "person" ? allow({ person: principal.person }) : NOT_A_PERSON),
		},
	);
});

function signInIn({ principal }: Ctx<PiRoamPrincipal>) {
	if (principal?.kind !== "person" || principal.signIn === undefined) {
		throw forbidden("trail: a screen needs a sign-in", { message: messages.message("noSignIn") });
	}
	return principal.signIn;
}

const OWN = { tokens: [], own: true } as const;
const NOT_AN_AGENT = deny("trail: only a session's agents use its tools");
const NOT_A_PERSON = deny("trail: only a person has a screen");
