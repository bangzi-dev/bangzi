import { expect, test } from "bun:test";
import {
  composeDuration,
  decomposeDuration,
  formatDurationAmount,
  parseDurationString,
  parseTotalSeconds,
} from "@/lib/duration";

const ALL = ["second", "minute", "hour", "day"] as const;

test("composeDuration converts an amount in a unit to whole seconds", () => {
  expect(composeDuration(5, "hour")).toBe(18000);
  expect(composeDuration(90, "second")).toBe(90);
  expect(composeDuration(1.5, "minute")).toBe(90);
  expect(composeDuration(0, "day")).toBe(0);
  // Fractional seconds and nonsense are rejected, never rounded into validity.
  expect(composeDuration(1.5, "second")).toBeNull();
  expect(composeDuration(-1, "minute")).toBeNull();
  expect(composeDuration(Number.NaN, "day")).toBeNull();
});

test("decomposeDuration picks the largest allowed unit that divides the total", () => {
  expect(decomposeDuration(18000, ALL)).toEqual({ amount: 5, unit: "hour" });
  expect(decomposeDuration(60, ALL)).toEqual({ amount: 1, unit: "minute" });
  expect(decomposeDuration(86400, ALL)).toEqual({ amount: 1, unit: "day" });
  expect(decomposeDuration(90, ALL)).toEqual({ amount: 90, unit: "second" });
  // Restricted unit sets (timeout, remind) stay inside their own units.
  expect(decomposeDuration(300, ["second", "minute"])).toEqual({ amount: 5, unit: "minute" });
  expect(decomposeDuration(90, ["second", "minute"])).toEqual({ amount: 90, unit: "second" });
  expect(decomposeDuration(5400, ["minute", "hour", "day"])).toEqual({ amount: 90, unit: "minute" });
  expect(decomposeDuration(3600, ["minute", "hour", "day"])).toEqual({ amount: 1, unit: "hour" });
});

test("decomposeDuration keeps zero and indivisible totals readable", () => {
  expect(decomposeDuration(0, ALL)).toEqual({ amount: 0, unit: "second" });
  expect(decomposeDuration(0, ["minute", "hour", "day"])).toEqual({ amount: 0, unit: "minute" });
  // No allowed unit divides it: the smallest unit carries the fractional amount.
  expect(decomposeDuration(3661, ["minute", "hour"])).toEqual({ amount: 3661 / 60, unit: "minute" });
});

test("decompose then compose round-trips whole-second totals", () => {
  for (const total of [10, 30, 60, 300, 1800, 18000, 86400]) {
    const split = decomposeDuration(total, ALL);
    expect(composeDuration(split.amount, split.unit)).toBe(total);
  }
});

test("parseTotalSeconds accepts only canonical whole-second text", () => {
  expect(parseTotalSeconds("18000")).toBe(18000);
  expect(parseTotalSeconds(" 60 ")).toBe(60);
  expect(parseTotalSeconds("0")).toBe(0);
  expect(parseTotalSeconds("")).toBeNull();
  expect(parseTotalSeconds("1.5")).toBeNull();
  expect(parseTotalSeconds("-5")).toBeNull();
  expect(parseTotalSeconds("5h")).toBeNull();
  expect(parseTotalSeconds("abc")).toBeNull();
});

test("formatDurationAmount drops a trailing .0", () => {
  expect(formatDurationAmount(2)).toBe("2");
  expect(formatDurationAmount(1.5)).toBe("1.5");
  expect(formatDurationAmount(0)).toBe("0");
});

test("parseDurationString reads compact duration strings", () => {
  expect(parseDurationString("5h")).toBe(18000);
  expect(parseDurationString("1h30m")).toBe(5400);
  expect(parseDurationString("90s")).toBe(90);
  expect(parseDurationString("2d")).toBe(172800);
  expect(parseDurationString("1.5h")).toBe(5400);
  expect(parseDurationString(" 1h 30m ")).toBe(5400);
  expect(parseDurationString("1h1h")).toBe(7200);
  expect(parseDurationString("90")).toBe(90);
});

test("parseDurationString rejects partial or non-whole-second input", () => {
  expect(parseDurationString("")).toBeNull();
  expect(parseDurationString("abc")).toBeNull();
  expect(parseDurationString("5x")).toBeNull();
  expect(parseDurationString("h")).toBeNull();
  expect(parseDurationString("1h30")).toBeNull();
  expect(parseDurationString("-5h")).toBeNull();
  expect(parseDurationString("1.5s")).toBeNull();
  expect(parseDurationString("90.5")).toBeNull();
});
