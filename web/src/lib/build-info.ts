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
