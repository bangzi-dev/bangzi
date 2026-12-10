import type { BuildInfo } from "@/lib/types";

/**
 * How long to wait before each retry, in milliseconds. The first retry is
 * short because the common failure is a deploy in progress: a single 502 from
 * the proxy while the new binary starts. The later ones cover a restart that
 * takes longer, and then the client stops: a version badge is not worth
 * hammering a server that is genuinely down, and the session refresh calls
 * back in anyway.
 */
const RETRY_DELAYS_MS = [1500, 5000, 15000];

const wait = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

/**
 * Fetches the build info, retrying transient failures with backoff.
 *
 * Returns null when every attempt failed. The caller keeps whatever it showed
 * before rather than blanking the footer, and can call this again later.
 */
export async function loadBuild(
  fetcher: () => Promise<BuildInfo>,
  options: { sleep?: (ms: number) => Promise<void>; delaysMs?: number[] } = {},
): Promise<BuildInfo | null> {
  const sleep = options.sleep ?? wait;
  const delays = options.delaysMs ?? RETRY_DELAYS_MS;

  for (let attempt = 0; ; attempt += 1) {
    try {
      return await fetcher();
    } catch {
      if (attempt >= delays.length) return null;
      await sleep(delays[attempt]);
    }
  }
}

/**
 * Fired when the build info may have changed, which in practice means the
 * operator turned the update check on or off. The badge listens, so the notice
 * appears without a reload.
 */
export const BUILD_REFRESH_EVENT = "bangzi:build-refresh";

/** The repository an operator pulls the server image from. */
export const PULL_IMAGE = "ghcr.io/bangzi-dev/bangzi";

/**
 * The command that upgrades a container deployment to a release.
 *
 * Building it in one place keeps the string the console shows and the string a
 * test asserts from drifting apart, and an empty tag produces no command rather
 * than a broken one.
 */
export function pullCommand(tag: string | undefined): string {
  return tag ? `docker pull ${PULL_IMAGE}:${tag}` : "";
}
