import { agentTool, described, obj } from "@earendil-works/pi-roam/v1";
import { chord } from "@earendil-works/pi-roam/v1/worker";
import { answered, type CodeModeTool, defineTool } from "@earendil-works/pi-roam/v1/worker/harness";
import { FilePath, Said, Suggest, TrailAgent, TrailTools } from "./own.ts";

export const TOOLS_DESCRIPTION =
	"The code review a person has open in Trail beside this chat: read it, and suggest comments on it.";

/** Code mode drops these past 400 characters. */
export const TOOLS_INSTRUCTIONS =
	"Start with read: it names the review, its files, call paths and open threads. diff gives one file with the line " +
	"numbers of its new version. suggest shows comments to the reviewer as drafts, which only they keep and send. Check " +
	"a claim first (read the code, run a test) and say how in `checked`. When asked to change a suggestion, suggest " +
	"the new text.";

/** What an agent does with the review its reader has open (docs/adr/0043). */
export const trailTools = (): readonly CodeModeTool[] => [
	defineTool({
		name: agentTool(TrailTools.name, "read"),
		description:
			"The review open in Trail as text: its name, commits, description, what it does to the public API, the paths " +
			"from entry points to the changed functions, its files, open threads with their ids, and what the reviewer is " +
			"looking at now. Answers { text }.",
		parameters: obj({}),
		structuredOutputSchema: Said,
		replay: "safe",
		execute: async (_args, _api, context) =>
			answered(await chord(async (ctx) => (await ctx.get(TrailAgent, {})).read({}, ctx), context)),
	}),
	defineTool({
		name: agentTool(TrailTools.name, "diff"),
		description:
			"One file of the review, whole, as unified lines: + and the new version's line number, - and the old one's, or " +
			"a space for an unchanged line. Print only the part you need. Answers { text }.",
		parameters: obj({ path: described(FilePath, "The file, as `read` lists it.") }),
		structuredOutputSchema: Said,
		replay: "safe",
		execute: async (args, _api, context) =>
			answered(await chord(async (ctx) => (await ctx.get(TrailAgent, {})).diff(args, ctx), context)),
	}),
	defineTool({
		name: agentTool(TrailTools.name, "suggest"),
		description:
			"Suggests comments on the review. Each shows under its lines in Trail and in this chat, for the reviewer to " +
			"keep, edit or discard: write it as they would say it to the author, in one or two sentences. Suggest only " +
			"what is worth the author's time. Answers { text }: how many are shown, and why any isn't.",
		parameters: Suggest,
		structuredOutputSchema: Said,
		replay: "safe",
		execute: async (args, _api, context) =>
			answered(await chord(async (ctx) => (await ctx.get(TrailAgent, {})).suggest(args, ctx), context)),
	}),
];
