import { afterEach, describe, expect, test } from "bun:test";
import { navigate, parseRoute, routeHref, routePath } from "@/lib/router";

test("parses the static routes", () => {
  expect(parseRoute("")).toEqual({ name: "overview" });
  expect(parseRoute("#/")).toEqual({ name: "overview" });
  expect(parseRoute("#/monitors")).toEqual({ name: "monitors" });
  expect(parseRoute("#/channels")).toEqual({ name: "channels" });
  expect(parseRoute("#/plugins")).toEqual({ name: "plugins" });
  expect(parseRoute("#/probes")).toEqual({ name: "probes" });
  expect(parseRoute("#/settings")).toEqual({ name: "settings" });
});

test("parses a monitor detail route and ignores the query string", () => {
  expect(parseRoute("#/monitors/42")).toEqual({ name: "monitor", id: 42 });
  expect(parseRoute("#/monitors/42?tab=incidents")).toEqual({ name: "monitor", id: 42 });
});

test("parses the monitor create and edit routes with their query params", () => {
  expect(parseRoute("#/monitors/new")).toEqual({ name: "monitor-new" });
  expect(parseRoute("#/monitors/new?kind=dns")).toEqual({ name: "monitor-new", kind: "dns" });
  expect(parseRoute("#/monitors/new?clone=7")).toEqual({ name: "monitor-new", cloneId: 7 });
  expect(parseRoute("#/monitors/new?kind=nope&clone=0")).toEqual({ name: "monitor-new" });
  expect(parseRoute("#/monitors/42/edit")).toEqual({ name: "monitor-edit", id: 42 });
  expect(routePath({ name: "monitor-new", kind: "http", cloneId: 3 })).toBe("/monitors/new?clone=3&kind=http");
  expect(routePath({ name: "monitor-edit", id: 9 })).toBe("/monitors/9/edit");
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
    { name: "monitor-new" },
    { name: "monitor-new", kind: "tcp", cloneId: 4 },
    { name: "monitor-edit", id: 12 },
    { name: "probes" },
    { name: "settings" },
  ] as const) {
    expect(parseRoute(routeHref(route))).toEqual(route);
  }
  expect(routePath({ name: "monitor", id: 7 })).toBe("/monitors/7");
  expect(routeHref({ name: "overview" })).toBe("#/");
});

describe("navigate", () => {
  // Minimal window/history stand-ins: enough to pin down that navigate
  // uses pushState (never a fragment assignment, which would scroll the
  // outgoing page) and no-ops when the route is already current.
  const originalWindow = globalThis.window;
  const originalHashChangeEvent = globalThis.HashChangeEvent;
  let pushed: string[] = [];
  let dispatched: string[] = [];

  function installWindow(initialHash: string) {
    pushed = [];
    dispatched = [];
    const stub = {
      location: { hash: initialHash },
      history: {
        pushState: (_state: unknown, _title: string, url: string) => {
          pushed.push(url);
          stub.location.hash = url;
        },
      },
      dispatchEvent: (event: { type: string }) => {
        dispatched.push(event.type);
        return true;
      },
    };
    globalThis.window = stub as unknown as Window & typeof globalThis;
    globalThis.HashChangeEvent = class {
      readonly type = "hashchange";
    } as unknown as typeof HashChangeEvent;
    return stub;
  }

  afterEach(() => {
    globalThis.window = originalWindow;
    globalThis.HashChangeEvent = originalHashChangeEvent;
  });

  test("pushes the new hash and announces it", () => {
    installWindow("#/");
    navigate({ name: "monitors" });
    expect(pushed).toEqual(["#/monitors"]);
    expect(dispatched).toEqual(["hashchange"]);
  });

  test("navigating to the current route is a no-op (no duplicate history entry)", () => {
    installWindow("#/monitors");
    navigate({ name: "monitors" });
    expect(pushed).toEqual([]);
    expect(dispatched).toEqual([]);
  });

  test("detail routes push their parameterized path", () => {
    installWindow("#/monitors");
    navigate({ name: "monitor", id: 42 });
    expect(pushed).toEqual(["#/monitors/42"]);
  });
});
