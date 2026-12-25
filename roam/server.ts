import { defineFacet, invalid } from "@earendil-works/pi-roam/v1";
import { admitOwner } from "@earendil-works/pi-roam/v1/server";
import { messages } from "./messages.ts";
import { type ChangedFile, type FileDiff, Reviewer, TrailProcess } from "./own.ts";
import { TrailError, TrailServer } from "./trail-server.ts";

export default defineFacet((host) => {
	host.serve(TrailProcess, (_params, self) => {
		const trail = self.open(
			async () => new TrailServer(),
			(server) => server.close(),
		);
		return {
			open: async (range) => {
				const { review, files } = await refusing(trail.value.open(range));
				return {
					review,
					files: files.map(({ path, oldPath, status, binary = false }) => ({
						path,
						...(oldPath === undefined ? {} : { oldPath }),
						status: status as ChangedFile["status"],
						binary,
					})),
				};
			},
			fileDiff: async ({ review, path }) => {
				const { oldLines, newLines, rows, oldChanges, newChanges } = (await refusing(
					trail.value.fileDiff(review, path),
				)) as FileDiff;
				return { oldLines, newLines, rows, oldChanges, newChanges };
			},
		};
	});
	host.serve(
		Reviewer,
		(_params, _principal, _admitted, self) => {
			const trail = self.get(TrailProcess, {});
			return {
				open: (range, ctx) => trail.open(range, ctx),
				fileDiff: (file, ctx) => trail.fileDiff(file, ctx),
			};
		},
		{ admit: admitOwner },
	);
});

async function refusing<T>(call: Promise<T>): Promise<T> {
	try {
		return await call;
	} catch (error) {
		if (!(error instanceof TrailError)) throw error;
		throw invalid("args", `trail: ${error.message}`, { message: messages.message("trailSays", error.message) });
	}
}
