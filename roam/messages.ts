import { trailPlugin } from "./plugin.ts";

export const messages = trailPlugin.messages({
	en: {
		app: "Trail",
		screen: "Trail's screen",
		connecting: "Connecting to trail",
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
		keyEsc: "Esc",
		keyTab: "Tab",
		keyEnter: "Enter",
		keyCtrl: "Ctrl",
		keyLeft: "Left",
		keyRight: "Right",
		keyUp: "Up",
		keyDown: "Down",
		keyKeyboard: "Keyboard",
	},
});
