import { expect, test } from "bun:test";
import { isHttpUrl, isSlug, parseBoundedInteger, validateHeaderRows } from "@/lib/form-validation";
import { listTimeZones } from "@/lib/timezones";
import { monitorKindLabel, pluginKindLabel } from "@/lib/kind-label";
import { fieldsFromSchema } from "@/lib/schema-form";

test("parseBoundedInteger rejects empty, fractional and out-of-range input instead of coercing it", () => {
  expect(parseBoundedInteger("", 1)).toBeNull();
  expect(parseBoundedInteger("  ", 0)).toBeNull();
  expect(parseBoundedInteger("1.5", 0)).toBeNull();
  expect(parseBoundedInteger("abc", 0)).toBeNull();
  expect(parseBoundedInteger("0", 1)).toBeNull();
  expect(parseBoundedInteger("367", 1, 365)).toBeNull();
  expect(parseBoundedInteger("60", 1)).toBe(60);
  expect(parseBoundedInteger(" 90 ", 1, 365)).toBe(90);
  expect(parseBoundedInteger("0", 0)).toBe(0);
});

test("isHttpUrl accepts only absolute http(s) URLs", () => {
  expect(isHttpUrl("https://registry.npmjs.org")).toBe(true);
  expect(isHttpUrl("http://127.0.0.1:8080/registry.json")).toBe(true);
  expect(isHttpUrl("registry.npmjs.org")).toBe(false);
  expect(isHttpUrl("ftp://example.com")).toBe(false);
  expect(isHttpUrl("")).toBe(false);
});

test("isSlug accepts lowercase segments joined by single dashes", () => {
  expect(isSlug("status")).toBe(true);
  expect(isSlug("my-status-2")).toBe(true);
  expect(isSlug("MyStatus")).toBe(false);
  expect(isSlug("-leading")).toBe(false);
  expect(isSlug("trailing-")).toBe(false);
  expect(isSlug("double--dash")).toBe(false);
  expect(isSlug("under_score")).toBe(false);
  expect(isSlug("")).toBe(false);
});

test("validateHeaderRows ignores blank rows but reports incomplete and duplicate rows", () => {
  expect(validateHeaderRows([{ key: "", value: "" }]).isValid).toBe(true);
  expect(
    validateHeaderRows([
      { key: "Accept", value: "application/json" },
      { key: "", value: "" },
    ]).isValid,
  ).toBe(true);

  const incomplete = validateHeaderRows([{ key: "X-Token", value: "" }]);
  expect(incomplete.isValid).toBe(false);
  expect(incomplete.errors).toEqual({ 0: "incomplete" });

  const duplicate = validateHeaderRows([
    { key: "Accept", value: "a" },
    { key: "accept", value: "b" },
  ]);
  expect(duplicate.isValid).toBe(false);
  expect(duplicate.errors).toEqual({ 0: "duplicate", 1: "duplicate" });
});

test("listTimeZones always contains the local zone and any stored extra zone", () => {
  const local = Intl.DateTimeFormat().resolvedOptions().timeZone;
  expect(listTimeZones()).toContain(local);
  expect(listTimeZones()[0]).toBe(local);
  expect(listTimeZones("Custom/Zone")[0]).toBe("Custom/Zone");
  // An extra zone that is already listed is not duplicated.
  const zones = listTimeZones(local);
  expect(zones.filter((zone) => zone === local)).toHaveLength(1);
});

test("kind labels localize known kinds and pass unknown ones through", () => {
  const t = (key: string) => `tr:${key}`;
  expect(pluginKindLabel(t as never, "notifier")).toBe("tr:plugins.kind.notifier");
  expect(pluginKindLabel(t as never, "custom")).toBe("custom");
  expect(monitorKindLabel(t as never, "http")).toBe("tr:monitors.kind.http");
  expect(monitorKindLabel(t as never, "carrier-pigeon")).toBe("carrier-pigeon");
});

test("a JSON field's placeholder comes from its object example, stringified", () => {
  const fields = fieldsFromSchema({
    type: "object",
    properties: {
      headers: { type: "object", examples: [{ Accept: "application/json" }] },
    },
  });
  expect(fields[0]?.placeholder).toBe('{"Accept":"application/json"}');
});

test("a secret field never receives an example placeholder", () => {
  const fields = fieldsFromSchema({
    type: "object",
    properties: {
      token: { type: "string", format: "password", examples: ["s3cret-example"] },
    },
  });
  expect(fields[0]?.placeholder).toBeUndefined();
});

import { PROVIDER_META, providerLabel } from "@/components/provider-icon";

test("every analytics provider has a label and monogram tile", () => {
  expect(Object.keys(PROVIDER_META).sort()).toEqual(["google", "matomo", "plausible", "rybbit", "umami"]);
  for (const meta of Object.values(PROVIDER_META)) {
    expect(meta.label.length).toBeGreaterThan(0);
    expect(meta.initials.length).toBeGreaterThan(0);
  }
  expect(providerLabel("google")).toBe("Google Analytics");
  expect(providerLabel("unknown-provider")).toBe("unknown-provider");
});

import { isBareHostname, normalizeDomain } from "@/lib/form-validation";

test("isBareHostname mirrors the server's bare-hostname rule", () => {
  expect(isBareHostname("status.example.com")).toBe(true);
  expect(isBareHostname("example.com")).toBe(true);
  expect(isBareHostname("a.b")).toBe(true);
  // Case and surrounding whitespace are normalised away, as on the server.
  expect(isBareHostname("  Status.Example.COM ")).toBe(true);
  expect(normalizeDomain("  Status.Example.COM ")).toBe("status.example.com");

  expect(isBareHostname("localhost")).toBe(false);
  expect(isBareHostname("https://example.com")).toBe(false);
  expect(isBareHostname("example.com:8080")).toBe(false);
  expect(isBareHostname("example.com/path")).toBe(false);
  expect(isBareHostname("-bad.example.com")).toBe(false);
  expect(isBareHostname("bad-.example.com")).toBe(false);
  expect(isBareHostname("under_score.example.com")).toBe(false);
  expect(isBareHostname("")).toBe(false);
  expect(isBareHostname(`${"a".repeat(64)}.example.com`)).toBe(false);
});
