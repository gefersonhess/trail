import { execFileSync } from "node:child_process";
import { mkdir, mkdtemp, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";

export type Files = Readonly<Record<string, string | Uint8Array>>;

export async function repository(base: Files, head: Files): Promise<string> {
	const dir = await mkdtemp(join(tmpdir(), "trail-roam-"));
	const git = (...args: string[]) =>
		execFileSync("git", ["-C", dir, "-c", "user.name=Ana", "-c", "user.email=ana@example.com", ...args]);
	const commit = async (files: Files, message: string) => {
		for (const [path, content] of Object.entries(files)) {
			await mkdir(dirname(join(dir, path)), { recursive: true });
			await writeFile(join(dir, path), content);
		}
		git("add", "-A");
		git("commit", "-q", "-m", message);
	};
	git("init", "-q", "-b", "main");
	await commit(base, "base");
	git("checkout", "-q", "-b", "feature");
	await commit(head, "head");
	return dir;
}
