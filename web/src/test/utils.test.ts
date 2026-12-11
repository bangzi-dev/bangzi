import { expect, test } from "bun:test";
import { ApiError } from "@/lib/api";
import { translate } from "@/lib/i18n";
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
});

test("passes the translated text through when the UI supplies it", () => {
  const text = () => "Network error — check your connection and try again";
  expect(errorMessage(new TypeError("Failed to fetch"), text)).toBe(text());
});

// The sentinel must resolve to real copy in every shipped language; the
// render sites call t("state.networkError"), so a missing or empty entry
// would put either the sentinel or a blank line on screen.
test("state.networkError resolves to non-empty copy in all ten languages", () => {
  for (const language of ["en", "zh", "zh-TW", "ja", "pt-BR", "de", "fr", "es", "ko", "ru"] as const) {
    const copy = translate(language, "state.networkError");
    expect(copy.length).toBeGreaterThan(0);
    expect(copy).not.toBe("state.networkError");
  }
  expect(errorMessage(new TypeError("Failed to fetch"), () => translate("zh", "state.networkError"))).toBe(
    "网络错误，请检查连接后重试",
  );
});

// The PR's core claim: HTTP failures (ApiError, a plain Error subclass) are
// never network errors, even if the server's message happens to mention
// fetching. Lock it against the real class, not a stand-in.
test("leaves ApiError untouched, even with fetch-like wording", () => {
  const apiError = new ApiError({ message: "HTTP 500" }, 500);
  expect(apiError).toBeInstanceOf(Error);
  expect(apiError).not.toBeInstanceOf(TypeError);
  expect(isNetworkError(apiError)).toBe(false);
  expect(errorMessage(apiError)).toBe("HTTP 500");

  // Immune by construction, not by wording: ApiError never satisfies the
  // TypeError arm, and its messages are never in the native set verbatim.
  const fetchy = new ApiError({ message: "Failed to fetch upstream" }, 502);
  expect(isNetworkError(fetchy)).toBe(false);
  expect(errorMessage(fetchy)).toBe("Failed to fetch upstream");
  expect(errorMessage(fetchy, () => "translated")).toBe("Failed to fetch upstream");
});

test("leaves other errors and non-Error values untouched", () => {
  expect(isNetworkError(new Error("HTTP 500"))).toBe(false);
  expect(errorMessage(new Error("HTTP 500"))).toBe("HTTP 500");
  expect(errorMessage("plain string")).toBe("plain string");
  // A plain Error carrying a browser fetch message still counts: the wording
  // is unambiguous even when the constructor is not TypeError.
  expect(isNetworkError(new Error("Failed to fetch"))).toBe(true);
  // Non-Error inputs never take the network branch.
  expect(isNetworkError(null)).toBe(false);
  expect(isNetworkError(undefined)).toBe(false);
  expect(isNetworkError("Failed to fetch")).toBe(false);
  expect(errorMessage(null)).toBe("null");
  expect(errorMessage(undefined)).toBe("undefined");
  expect(errorMessage(42)).toBe("42");
  expect(errorMessage({ code: 1 })).toBe("[object Object]");
});

// Programming-error TypeErrors are not network failures: a TypeError whose
// message mentions neither fetch nor network passes through verbatim, so a
// bug report stays diagnosable instead of becoming "check your connection".
test("does not swallow unrelated TypeErrors", () => {
  const bug = new TypeError("Cannot read properties of undefined (reading 'x')");
  expect(isNetworkError(bug)).toBe(false);
  expect(errorMessage(bug)).toBe("Cannot read properties of undefined (reading 'x')");
  // Clipboard denial is a DOMException, not a TypeError — also untouched.
  const denied = new DOMException("Write permission denied", "NotAllowedError");
  expect(isNetworkError(denied)).toBe(false);
});
