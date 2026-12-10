import { describe, expect, test } from "bun:test";
import { createQueryClient } from "@/lib/query-client";

describe("createQueryClient", () => {
  test("defaults encode the console's refresh policy", () => {
    const queries = createQueryClient().getDefaultOptions().queries;
    expect(queries?.staleTime).toBe(0);
    expect(queries?.gcTime).toBe(5 * 60_000);
    expect(queries?.refetchOnWindowFocus).toBe(false);
    expect(queries?.refetchOnMount).toBe(true);
    expect(queries?.retry).toBe(false);
  });
});
