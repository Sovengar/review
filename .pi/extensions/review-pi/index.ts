/**
 * review-pi — the thin process client between Pi and the review cockpit.
 *
 * It owns process boundaries only: a turn snapshot on agent start, a settle
 * snapshot when the agent stops, and exactly one user message when the
 * handoff action is "send". All review state lives in git refs and .review/.
 */

import { spawnSync } from "node:child_process";
import { existsSync, readFileSync, rmSync } from "node:fs";
import { basename, extname, join } from "node:path";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

type Delivery = "send" | "steer" | "followUp";
type Scope = "turn" | "session" | "workspace";

interface Handoff {
	v: number;
	type: string;
	action: "send" | "cancel";
	delivery: Delivery;
	bundleId: string;
	markdown: string;
	comments: unknown[];
}

function reviewBin(): string {
	return process.env.REVIEW_BIN || "review";
}

function sessionId(ctx: { sessionManager: { getSessionFile(): string | undefined } }): string {
	const file = ctx.sessionManager.getSessionFile();
	const raw = file ? basename(file, extname(file)) : "pi_session";
	const clean = raw.replace(/[^A-Za-z0-9_-]/g, "_");
	return clean || "pi_session";
}

function handoffPath(cwd: string): string {
	return join(cwd, ".review", "handoff.json");
}

async function review(pi: ExtensionAPI, cwd: string, args: string[]) {
	return pi.exec(reviewBin(), args, { cwd, timeout: 20_000 }).catch((err: unknown) => {
		console.error("review:", err);
		return { code: 1, stdout: "", stderr: String(err) };
	});
}

function readHandoff(path: string): Handoff | null {
	if (!existsSync(path)) return null;
	try {
		const parsed = JSON.parse(readFileSync(path, "utf8")) as Handoff;
		if (parsed.v !== 1) return null;
		if (parsed.action !== "send" && parsed.action !== "cancel") return null;
		return parsed;
	} catch {
		return null;
	}
}

function parseArgs(args: string): { scope: Scope; delivery: Delivery } {
	const words = args.trim().split(/\s+/).filter(Boolean);
	let scope: Scope = "turn";
	let delivery: Delivery = "send";
	for (const word of words) {
		switch (word) {
			case "session":
				scope = "session";
				break;
			case "workspace":
				scope = "workspace";
				break;
			case "steer":
				delivery = "steer";
				break;
			case "followUp":
			case "followup":
				delivery = "followUp";
				break;
		}
	}
	return { scope, delivery };
}

export default function (pi: ExtensionAPI) {
	pi.registerCommand("review", {
		description: "Review agent-authored changes (usage: /review [session|workspace] [steer|followUp])",
		handler: async (args, ctx) => {
			if (ctx.mode !== "tui") {
				ctx.ui.notify("review requires interactive mode", "error");
				return;
			}
			const id = sessionId(ctx);
			const { scope, delivery } = parseArgs(args);

			// Settle the current turn before opening a review so turn scope is the
			// diff of the work just finished, not an older boundary.
			await review(pi, ctx.cwd, ["snapshot", "--session", id, "--kind", "turn"]);

			const path = handoffPath(ctx.cwd);
			rmSync(path, { force: true });

			const exitCode = await ctx.ui.custom<number | null>((tui, _theme, _kb, done) => {
				tui.stop();
				process.stdout.write("\x1b[2J\x1b[H");
				const result = spawnSync(
					reviewBin(),
					["tui", "--scope", scope, "--session", id, "--handoff", path, "--delivery", delivery],
					{ stdio: "inherit", cwd: ctx.cwd, env: process.env },
				);
				tui.start();
				tui.requestRender(true);
				done(result.status ?? 1);
				return { render: () => [], invalidate: () => {} };
			});

			if (exitCode !== 0) {
				ctx.ui.notify("review cockpit exited with an error", "error");
				return;
			}

			const handoff = readHandoff(path);
			if (handoff === null) {
				// Missing or unparsable handoff is a cancel: deliver nothing.
				ctx.ui.notify("review cancelled", "info");
				return;
			}
			if (handoff.action !== "send") {
				ctx.ui.notify("review cancelled", "info");
				return;
			}
			// Exactly one structured user message. The core already marked the
			// delivered comments sent when it wrote the handoff.
			pi.sendUserMessage(handoff.markdown, { deliverAs: handoff.delivery || "send" });
		},
	});

	pi.on("agent_start", async (_event, ctx) => {
		const id = sessionId(ctx);
		await review(pi, ctx.cwd, ["snapshot", "--session", id, "--kind", "turn"]);
	});

	pi.on("agent_settled", async (_event, ctx) => {
		const id = sessionId(ctx);
		await review(pi, ctx.cwd, ["snapshot", "--session", id, "--kind", "turn"]);
	});
}
