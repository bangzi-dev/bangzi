import { afterEach, describe, expect, test } from "bun:test";
import { clearAsyncCache, readAsyncCache, writeAsyncCache } from "@/lib/async-cache";

afterEach(() => clearAsyncCache());

describe("async cache", () => {
  test("a miss is reported as a miss", () => {
    expect(readAsyncCache("missing")).toEqual({ hit: false });
  });

  test("a stored value comes back under its key only", () => {
    writeAsyncCache("dashboard", { up: 2 });
    expect(readAsyncCache("dashboard")).toEqual({ hit: true, value: { up: 2 } });
    expect(readAsyncCache("monitors")).toEqual({ hit: false });
  });

  test("a cached undefined is a hit, not a miss", () => {
    writeAsyncCache("plugin:none", undefined);
    expect(readAsyncCache("plugin:none")).toEqual({ hit: true, value: undefined });
  });

  test("writing over a key replaces the previous payload", () => {
    writeAsyncCache("plugins", [1]);
    writeAsyncCache("plugins", [1, 2]);
    expect(readAsyncCache("plugins")).toEqual({ hit: true, value: [1, 2] });
  });

  test("clearing drops every entry", () => {
    writeAsyncCache("a", 1);
    writeAsyncCache("b", 2);
    clearAsyncCache();
    expect(readAsyncCache("a")).toEqual({ hit: false });
    expect(readAsyncCache("b")).toEqual({ hit: false });
  });
});
