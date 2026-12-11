import { describe, expect, test } from "bun:test";
import { commitUrl, releaseUrl } from "@/components/project-links";

describe("releaseUrl", () => {
  test("names the tag's release page", () => {
    expect(releaseUrl("v0.0.3")).toBe("https://github.com/bangzi-dev/bangzi/releases/tag/v0.0.3");
  });

  test("says nothing when there is no tag to name", () => {
    expect(releaseUrl(undefined)).toBe("");
    expect(releaseUrl("")).toBe("");
  });
});

describe("commitUrl", () => {
  test("names the full SHA's commit page", () => {
    expect(commitUrl("f7548c032b90bd01a249d4a8612e2b2da9fa")).toBe(
      "https://github.com/bangzi-dev/bangzi/commit/f7548c032b90bd01a249d4a8612e2b2da9fa",
    );
  });

  test("accepts a short SHA, which GitHub resolves too", () => {
    expect(commitUrl("f7548c0")).toBe("https://github.com/bangzi-dev/bangzi/commit/f7548c0");
  });

  test("says nothing for a value that cannot name a commit", () => {
    expect(commitUrl(undefined)).toBe("");
    expect(commitUrl("")).toBe("");
    expect(commitUrl("not-a-sha")).toBe("");
    expect(commitUrl("f7548c032b90bd01a249d4a8612e2b2da9faextra")).toBe("");
  });
});
