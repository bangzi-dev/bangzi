import { expect, test } from "bun:test";
import { errorMessage, isNetworkError, NETWORK_ERROR } from "@/lib/utils";

// fetch() rejects with a browser-generated TypeError ("Failed to fetch" in
// Chromium, "Load failed" in WebKit, "NetworkError when attempting to fetch
// resource." in Firefox). Those messages are English in every UI language, so
// errorMessage must never hand them to the screen: it returns the sentinel,
// which the UI layer replaces with the translated state.networkError text.
test("maps native fetch TypeErrors to the network-error sentinel", () => {
  for (const message of ["Failed to fetch", "Load failed", "NetworkError when attempting to fetch resource."]) {
    const error = new TypeError(message);
    expect(isNetworkError(error)).toBe(true);
    expect(errorMessage(error)).toBe(NETWORK_ERROR);
  }
  // Any TypeError is a fetch-level failure in this codebase (ApiError is a
  // plain Error), even with a vendor-specific wording.
  expect(isNetworkError(new TypeError("fetch failed"))).toBe(true);
});

test("passes the translated text through when the UI supplies it", () => {
  const text = () => "Network error — check your connection and try again";
  expect(errorMessage(new TypeError("Failed to fetch"), text)).toBe(text());
});

test("leaves ApiError and other errors untouched", () => {
  const apiError = new Error("HTTP 500");
  expect(isNetworkError(apiError)).toBe(false);
  expect(errorMessage(apiError)).toBe("HTTP 500");
  expect(errorMessage("plain string")).toBe("plain string");
  expect(isNetworkError(new Error("Failed to fetch"))).toBe(true);
});
