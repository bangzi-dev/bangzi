import { expect, test } from "bun:test";
import {
  EMPTY,
  formatBuildDetail,
  formatBuildVersion,
  formatDuration,
  formatInterval,
  formatLatency,
  formatPercent,
  formatRelativeTime,
  formatUptimeDuration,
} from "@/lib/format";

test("formats latency with a unit that keeps columns narrow", () => {
  expect(formatLatency(0.4)).toBe("<1 ms");
  expect(formatLatency(12.6)).toBe("13 ms");
  expect(formatLatency(999)).toBe("999 ms");
  expect(formatLatency(1500)).toBe("1.50 s");
  expect(formatLatency(undefined)).toBe(EMPTY);
});

test("formats availability as a percentage with two decimals", () => {
  expect(formatPercent(1, 2, "en-US")).toBe("100.00%");
  expect(formatPercent(0.9995, 2, "en-US")).toBe("99.95%");
  expect(formatPercent(0, 2, "en-US")).toBe("0.00%");
  expect(formatPercent(undefined)).toBe(EMPTY);
});

test("formats a duration with at most two units", () => {
  expect(formatDuration(90061, "en-US")).toBe("1 day 1 hr");
  expect(formatDuration(312, "en-US")).toBe("5 min 12 sec");
  expect(formatDuration(45, "en-US")).toBe("45 sec");
  expect(formatDuration(0, "en-US")).toBe("0 sec");
  expect(formatDuration(-1)).toBe(EMPTY);
});

test("formats relative time against a fixed clock", () => {
  const now = Date.parse("2024-05-06T12:00:00Z");
  expect(formatRelativeTime("2024-05-06T11:57:00Z", now, "en-US")).toBe("3 minutes ago");
  expect(formatRelativeTime("2024-05-06T12:00:00Z", now, "en-US")).toBe("now");
  expect(formatRelativeTime("2024-05-04T12:00:00Z", now, "en-US")).toBe("2 days ago");
  expect(formatRelativeTime(undefined, now)).toBe(EMPTY);
  expect(formatRelativeTime("not-a-date", now)).toBe(EMPTY);
});

test("formats an uptime streak as up to four abbreviated units", () => {
  const fiveMonths = 5 * 2592000 + 23 * 86400 + 11 * 3600 + 40 * 60;
  expect(formatUptimeDuration(fiveMonths)).toBe("5mo 23d 11h 40m");
  expect(formatUptimeDuration(3600)).toBe("1h");
  expect(formatUptimeDuration(59)).toBe("59s");
  expect(formatUptimeDuration(0)).toBe("0s");
  expect(formatUptimeDuration(-1)).toBe(EMPTY);
});

test("formats a check interval with at most two units", () => {
  expect(formatInterval(1800)).toBe("30m");
  expect(formatInterval(90)).toBe("1m 30s");
  expect(formatInterval(86400)).toBe("1d");
  expect(formatInterval(0)).toBe(EMPTY);
});

test("labels the running build from the tag the server reports", () => {
  // The server sends both spellings; the client prints `tag` when it has one and
  // never guesses a v of its own. That is the whole version contract.
  expect(formatBuildVersion({ version: "0.0.1", tag: "v0.0.1" })).toBe("v0.0.1");
  expect(formatBuildVersion({ version: "0.0.1-rc.1", tag: "v0.0.1-rc.1" })).toBe("v0.0.1-rc.1");
  // A server that predates `tag` (or one probed by an older client build) still
  // answers with the bare form, which is what gets shown.
  expect(formatBuildVersion({ version: "0.0.1" })).toBe("0.0.1");
  // Source builds have no tag, and the client must not invent one.
  expect(formatBuildVersion({ version: "dev" })).toBe("dev");
  expect(formatBuildVersion({ version: "2026-01-02-gitabc" })).toBe("2026-01-02-gitabc");
  expect(formatBuildVersion(null)).toBe("");
  expect(formatBuildVersion({ version: "" })).toBe("");
});

test("puts the commit hash behind the version rather than beside it", () => {
  // The date stays raw RFC3339: this string exists to be pasted into a bug
  // report, and a localized time is neither unambiguous nor copy-pasteable.
  expect(formatBuildDetail({ version: "0.0.1", tag: "v0.0.1" })).toBe("v0.0.1");
  expect(formatBuildDetail({ version: "0.0.1", tag: "v0.0.1", commit: "1a2b3c4" })).toBe("v0.0.1 · 1a2b3c4");
  expect(formatBuildDetail({ version: "0.0.1", tag: "v0.0.1", commit: "1a2b3c4", date: "2026-12-10T00:00:00Z" })).toBe(
    "v0.0.1 · 1a2b3c4 · 2026-12-10T00:00:00Z",
  );
  expect(formatBuildDetail(undefined)).toBe("");
});
