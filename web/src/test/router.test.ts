import { expect, test } from "bun:test";
import { parseRoute, routeHref, routePath } from "@/lib/router";

test("parses the static routes", () => {
  expect(parseRoute("")).toEqual({ name: "overview" });
  expect(parseRoute("#/")).toEqual({ name: "overview" });
  expect(parseRoute("#/monitors")).toEqual({ name: "monitors" });
  expect(parseRoute("#/channels")).toEqual({ name: "channels" });
  expect(parseRoute("#/plugins")).toEqual({ name: "plugins" });
  expect(parseRoute("#/settings")).toEqual({ name: "settings" });
});

test("parses a monitor detail route and ignores the query string", () => {
  expect(parseRoute("#/monitors/42")).toEqual({ name: "monitor", id: 42 });
  expect(parseRoute("#/monitors/42?tab=incidents")).toEqual({ name: "monitor", id: 42 });
});

test("falls back to the overview for unknown paths", () => {
  expect(parseRoute("#/nope")).toEqual({ name: "overview" });
  expect(parseRoute("#/monitors/abc")).toEqual({ name: "overview" });
});

test("round-trips routes through paths and hrefs", () => {
  for (const route of [
    { name: "overview" },
    { name: "monitors" },
    { name: "monitor", id: 7 },
    { name: "settings" },
  ] as const) {
    expect(parseRoute(routeHref(route))).toEqual(route);
  }
  expect(routePath({ name: "monitor", id: 7 })).toBe("/monitors/7");
  expect(routeHref({ name: "overview" })).toBe("#/");
});
