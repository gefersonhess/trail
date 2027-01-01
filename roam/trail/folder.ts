import type { Ctx, Host, PiRoamPrincipal, SessionId } from "@earendil-works/pi-roam/v1";
import { until, withAbortSignal } from "@earendil-works/pi-roam/v1";
import { ThisDevice } from "@earendil-works/pi-roam/v1/environments";
import { callerKey, OneThing, SessionAccess } from "@earendil-works/pi-roam/v1/server";
import { AgentKind } from "@earendil-works/pi-roam/v1/sessions";

/** A session that has no agent thing to read must not keep a review from saying so. */
const WAIT_MS = 5_000;

/**
 * The folder `session`'s main agent works in, when it is on the machine trail runs on and the person may write to that
 * agent: they reach its files through it anyway (docs/adr/0043). A page never names a folder itself.
 */
export async function folderOf(
	host: Pick<Host<PiRoamPrincipal>, "root">,
	session: SessionId,
	ctx: Ctx<PiRoamPrincipal>,
): Promise<string | undefined> {
	const caller = ctx.principal;
	if (caller?.kind !== "person") return undefined;
	const access = await ctx.get(SessionAccess, { session, callerKey: callerKey(caller) });
	try {
		const now = await until(access.answer, (answer) => answer !== undefined, ctx);
		if (now?.ticks.includes("send") !== true) return undefined;
		return await host.root(
			async (root) => {
				const agent = await root.get(AgentKind.contract, { workspace: session, thing: now.agentThing });
				const machine = await root.get(OneThing, { kind: ThisDevice.name });
				try {
					const main = await until(agent.main, (key) => key !== null, root);
					const settings = await until(agent.settings, () => true, root);
					const own = settings.rows.find(({ conversation }) => conversation === main)?.location;
					const where = own === undefined ? await until(agent.location, () => true, root) : own;
					const here: string = await until(machine.thing, () => true, root);
					return where?.machine === here ? where.folder : undefined;
				} finally {
					agent.release();
					machine.release();
				}
			},
			withAbortSignal(AbortSignal.timeout(WAIT_MS), ctx),
		);
	} finally {
		access.release();
	}
}
