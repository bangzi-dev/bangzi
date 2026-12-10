import { describe, expect, test } from "bun:test";
import { loadBuild, pullCommand } from "@/lib/build-info";
import type { BuildInfo } from "@/lib/types";

const release: BuildInfo = { version: "0.0.1", tag: "v0.0.1" };

// Collects the delays a load asked for, so a test can assert the backoff
// without waiting for it.
function recorder() {
  const delays: number[] = [];
  return {
    delays,
    sleep: (ms: number) => {
      delays.push(ms);
      return Promise.resolve();
    },
  };
}

describe("loadBuild", () => {
  test("returns the first answer without sleeping", async () => {
    const { delays, sleep } = recorder();
    const info = await loadBuild(() => Promise.resolve(release), { sleep });
    expect(info).toEqual(release);
    expect(delays).toEqual([]);
  });

  test("retries a transient failure and keeps the answer", async () => {
    const { delays, sleep } = recorder();
    let calls = 0;
    const info = await loadBuild(
      () => {
        calls += 1;
        return calls === 1 ? Promise.reject(new Error("502")) : Promise.resolve(release);
      },
      { sleep },
    );
    expect(info).toEqual(release);
    expect(calls).toBe(2);
    expect(delays.length).toBe(1);
  });

  test("backs off further on each attempt, and gives up quietly", async () => {
    const { delays, sleep } = recorder();
    let calls = 0;
    const info = await loadBuild(
      () => {
        calls += 1;
        return Promise.reject(new Error("down"));
      },
      { sleep, delaysMs: [10, 100] },
    );
    // A version badge is not worth an unhandled rejection or a broken page.
    expect(info).toBeNull();
    expect(calls).toBe(3);
    expect(delays).toEqual([10, 100]);
  });

  test("always waits between attempts", async () => {
    const { delays, sleep } = recorder();
    await loadBuild(() => Promise.reject(new Error("down")), { sleep });
    expect(delays.every((ms) => ms > 0)).toBe(true);
  });
});

describe("pullCommand", () => {
  test("names the image and the tag an operator upgrades to", () => {
    expect(pullCommand("v0.2.0")).toBe("docker pull ghcr.io/bangzi-dev/bangzi:v0.2.0");
  });

  test("says nothing when there is no tag to pull", () => {
    expect(pullCommand(undefined)).toBe("");
    expect(pullCommand("")).toBe("");
  });
});
