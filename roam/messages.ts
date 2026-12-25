import { trailPlugin } from "./plugin.ts";

export const messages = trailPlugin.messages({
	en: {
		app: "Trail",
		repo: "Folder of the repository, on the Pi Roam server",
		base: "Base",
		head: "Head",
		open: "Open review",
		openAgain: "Open again",
		newReview: "New review",
		opening: "Opening the review",
		loadingDiff: "Reading the diff",
		ownerOnly: "Only the owner of this Pi can review with Trail for now.",
		noFiles: "Nothing changed between these two revisions.",
		pickFile: "Pick a file to see its diff.",
		binaryFile: "This is a binary file, so it has no lines to show.",
		noLines: "No lines changed in this file.",
		files: (count: number) => (count === 1 ? "1 file changed" : `${count} files changed`),
		folded: (count: number) => (count === 1 ? "Show 1 unchanged line" : `Show ${count} unchanged lines`),
		trailSays: (reason: string) => reason,
	},
});
