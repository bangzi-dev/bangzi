import { expect, test } from "bun:test";
import { ApiError } from "@/lib/api";
import { translate, type TranslationKey } from "@/lib/i18n";
import {
  MARKET_ERROR_COPY,
  classifyMarketError,
  describeMarketFailure,
  hostOf,
  type MarketGroup,
} from "@/lib/market-error";

const en = (key: TranslationKey, params?: Record<string, string | number>) => translate("en", key, params);
const zh = (key: TranslationKey, params?: Record<string, string | number>) => translate("zh", key, params);

function failure(code: string | undefined, attempts: { url: string; reason: string; status?: number }[], message = "") {
  return new ApiError({ message: message || code || "boom", code, attempts }, 502);
}

test("maps every server reason onto a copy bucket", () => {
  const cases: [string, MarketGroup][] = [
    ["not_configured", "not_configured"],
    ["not_found", "not_found"],
    ["unauthorized", "access_denied"],
    ["forbidden", "access_denied"],
    ["parse", "invalid_index"],
    ["unsupported", "invalid_index"],
    ["timeout", "unreachable"],
    ["dns", "unreachable"],
    ["refused", "unreachable"],
    ["canceled", "unreachable"],
    ["read", "unreachable"],
    ["request", "unreachable"],
    ["server_error", "remote_error"],
    ["rate_limited", "remote_error"],
    ["status", "remote_error"],
  ];
  for (const [reason, group] of cases) {
    expect(classifyMarketError(failure(reason, [{ url: "https://cdn.test/index.json", reason }])).group).toBe(group);
  }
});

test("uses the first attempt when an older host sends no code", () => {
  const error = failure(undefined, [
    { url: "https://cdn.test/index.json", reason: "dns" },
    { url: "https://raw.test/index.json", reason: "dns" },
  ]);
  const result = classifyMarketError(error);
  expect(result.group).toBe("unreachable");
  expect(result.hosts).toEqual(["cdn.test", "raw.test"]);
});

test("falls back to the message when the envelope has nothing to branch on", () => {
  const cases: [string, MarketGroup][] = [
    ["could not load the plugin index (https://cdn.test/i.json: status 404)", "not_found"],
    [
      "could not load the plugin index (https://cdn.test/i.json: parse index: unexpected end of JSON input)",
      "invalid_index",
    ],
    [
      "could not load the plugin index (https://cdn.test/i.json: dial tcp: lookup cdn.test: no such host)",
      "unreachable",
    ],
    ["could not load the plugin index (https://cdn.test/i.json: status 502)", "remote_error"],
    ["no plugin index URL is configured", "not_configured"],
    ["database is closed", "unknown"],
    // A host too old for the index: same bucket as a broken index, because the
    // operator's next move is the same -- read the message and upgrade or fix.
    ["index version 3 is newer than this host supports (2); upgrade bangzi to read it", "invalid_index"],
  ];
  for (const [message, group] of cases) {
    expect(classifyMarketError(new ApiError({ message }, 502)).group).toBe(group);
  }
});

test("keeps the http status that explains the failure", () => {
  const result = classifyMarketError(
    failure("not_found", [
      { url: "https://cdn.test/i.json", reason: "not_found", status: 404 },
      { url: "https://raw.test/i.json", reason: "server_error", status: 502 },
    ]),
  );
  expect(result.status).toBe(404);
});

test("interpolates the copy and drops a status the host never reported", () => {
  const unreachable = classifyMarketError(
    failure("dns", [
      { url: "https://cdn.test/i.json", reason: "dns" },
      { url: "https://raw.test/i.json", reason: "dns" },
    ]),
  );
  expect(describeMarketFailure(en, unreachable)).toContain("cdn.test、raw.test");
  expect(describeMarketFailure(zh, unreachable)).toContain("服务器访问不到");

  const denied = classifyMarketError(failure("forbidden", [{ url: "https://cdn.test/i.json", reason: "forbidden" }]));
  // The status is missing here, and an empty "()" would read as a broken string.
  expect(describeMarketFailure(en, denied)).toBe("The server is not allowed to read the index.");
});

test("has copy for every bucket in both languages", () => {
  for (const key of Object.values(MARKET_ERROR_COPY)) {
    expect(en(key).length).toBeGreaterThan(0);
    expect(zh(key).length).toBeGreaterThan(0);
  }
});

test("shows the address it was given when it is not a URL", () => {
  expect(hostOf("not a url")).toBe("not a url");
  expect(hostOf("")).toBe("");
  expect(hostOf("https://cdn.test:8443/a/b?x=1")).toBe("cdn.test:8443");
});
