import { trailPlugin } from "./plugin.ts";

export const messages = trailPlugin.messages({
	en: {
		app: "Trail",
		screen: "Trail's screen",
		connecting: "Starting trail. The first time after an install or an update takes a minute or two.",
		ended: "You closed trail.",
		moved: "This screen is open in another tab.",
		openAgain: "Open trail",
		useHere: "Use it here",
		noSignIn: "Sign in to Pi Roam in this browser to use Trail.",
		peopleOnly: "Only people can use Trail.",
		unknownHost: (host: string) => `${host} isn't a host this Pi uses with Trail.`,
		tokensTitle: "GitHub tokens",
		tokensNeeded: "Trail reads pull requests with a GitHub token of yours. Add one to start.",
		tokensHint:
			"Use a fine-grained token for the repositories you review, with Contents set to read-only. Set Pull requests to read and write to comment and submit reviews, or read-only just to read. Your tokens are encrypted, and nobody can read them back here, you included.",
		terminalSignIn:
			"Trail has the settings, inbox and GitHub sign-in of the trail in your terminal, so it needs no token here.",
		tokenFor: (host: string) => `Token for ${host}`,
		tokenSaved: (host: string) => `Trail has your token for ${host}.`,
		createToken: "Create a token on GitHub",
		save: "Save",
		remove: "Remove",
		start: "Start without a token",
		restarts: "Saving or removing a token restarts your open Trail screens.",
		sharedCode:
			"You sent code to this session's agent from Trail. Everyone you let in here can read it, whether or not their GitHub token allows it.",
		sentCode: "What was sent",
		sendReview: "send review",
		askAgent: "ask agent",
		comment: "comment",
		note: "note",
		chatBack: "to trail",
		chatClose: "close",
		chatInRoam: "open in Pi Roam",
		chatGone: "This chat can't be opened. Press gc in Trail for a new one.",
		copy: "copy",
		suggested: (count: number) => (count === 1 ? "Suggested a comment" : `Suggested ${count} comments`),
		suggesting: (count: number) => (count === 1 ? "Suggesting a comment" : `Suggesting ${count} comments`),
		openToAnswer: "Open Trail to answer",
		keep: "Keep",
		edit: "Edit",
		discard: "Discard",
		open: "Open",
		kept: "Kept as a draft",
		discarded: "Discarded",
		waitingTitle: "Trail",
		waiting: (count: number) =>
			count === 0
				? "Trail: nothing needs you now"
				: count === 1
					? "Trail: 1 review needs you"
					: `Trail: ${count} reviews need you`,
		openReviews: "Open Reviews",
		tomorrow: "Tomorrow",
		toolsTitle: "Trail",
		toolsNote: "What the agents may do with the review open in Trail beside their chat. Nothing goes to GitHub.",
		toolsHidden: "Agents have no Trail tools here.",
		toolRead: "Read the open review",
		toolDiff: "Read a file's diff",
		toolSuggest: "Suggest comments",
	},
});
