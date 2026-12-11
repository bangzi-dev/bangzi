import { expect, test } from "bun:test";
import { detectLanguage, translate, TRANSLATION_KEYS } from "@/lib/i18n";

test("looks a key up in the requested language", () => {
  expect(translate("en", "nav.monitors")).toBe("Monitors");
  expect(translate("zh", "nav.monitors")).toBe("监控项");
  expect(translate("zh-TW", "nav.monitors")).toBe("監控項目");
  expect(translate("ja", "nav.monitors")).toBe("監視項目");
  expect(translate("pt-BR", "nav.monitors")).toBe("Monitores");
  expect(translate("de", "nav.monitors")).toBe("Monitore");
  expect(translate("fr", "nav.monitors")).toBe("Moniteurs");
  expect(translate("es", "nav.monitors")).toBe("Monitores");
  expect(translate("ko", "nav.monitors")).toBe("모니터");
});

// Taiwan vocabulary is not just the Traditional characters: a mechanically
// converted string keeps mainland terms (令牌, 证书, 插件, 卸載) that a
// Taiwan reader would not write. These are the terms that must survive.
test("the Traditional dictionary uses Taiwan terms, not converted mainland ones", () => {
  expect(translate("zh-TW", "settings.apiTokens")).toBe("API 權杖");
  expect(translate("zh-TW", "monitors.certExpiryDays")).toContain("憑證");
  expect(translate("zh-TW", "plugins.uninstallTitle")).toBe("解除安裝外掛");
  expect(translate("zh-TW", "channels.title")).toBe("通知管道");
  expect(translate("zh-TW", "monitors.packetSize")).toBe("封包大小（位元組）");
  expect(translate("zh-TW", "action.logout")).toBe("登出");
  expect(translate("zh-TW", "statusPageEditor.domainInvalid")).toContain("純網域");
  expect(translate("zh-TW", "statusPageEditor.domainInvalid")).toContain("連接埠");
});

test("substitutes named parameters and leaves unknown ones alone", () => {
  expect(translate("en", "monitors.deleteConfirm", { name: "api" })).toBe(
    "Delete “api” and all of its check history? This cannot be undone.",
  );
  expect(translate("zh", "plugins.installConfirm", { name: "钉钉", version: "1.2.0" })).toBe(
    "安装“钉钉” 1.2.0？它只能获得自己声明的网络访问权限。",
  );
  expect(translate("en", "monitors.deleteConfirm", {})).toContain("{name}");
});

test("every key resolves to a non-empty string in all nine languages", () => {
  for (const key of TRANSLATION_KEYS) {
    expect(translate("en", key).length).toBeGreaterThan(0);
    expect(translate("zh", key).length).toBeGreaterThan(0);
    expect(translate("zh-TW", key).length).toBeGreaterThan(0);
    expect(translate("ja", key).length).toBeGreaterThan(0);
    expect(translate("pt-BR", key).length).toBeGreaterThan(0);
    expect(translate("de", key).length).toBeGreaterThan(0);
    expect(translate("fr", key).length).toBeGreaterThan(0);
    expect(translate("es", key).length).toBeGreaterThan(0);
    expect(translate("ko", key).length).toBeGreaterThan(0);
  }
});

// A dropped {placeholder} ships as literal text: translate() leaves unknown
// params untouched, and callers always pass the English parameter names.
// A translation that renames or drops one must fail here, not in production.
test("placeholders match across languages", () => {
  const placeholders = (text: string) =>
    [...text.matchAll(/\{(\w+)\}/g)]
      .map((match) => match[1])
      .sort()
      .join(",");
  for (const key of TRANSLATION_KEYS) {
    const expected = placeholders(translate("en", key));
    expect(placeholders(translate("zh", key))).toBe(expected);
    expect(placeholders(translate("zh-TW", key))).toBe(expected);
    expect(placeholders(translate("ja", key))).toBe(expected);
    expect(placeholders(translate("pt-BR", key))).toBe(expected);
    expect(placeholders(translate("de", key))).toBe(expected);
    expect(placeholders(translate("fr", key))).toBe(expected);
    expect(placeholders(translate("es", key))).toBe(expected);
    expect(placeholders(translate("ko", key))).toBe(expected);
  }
});

test("detects Chinese from a language list", () => {
  expect(detectLanguage(["zh-CN", "en-US"])).toBe("zh");
  expect(detectLanguage(["zh-SG"])).toBe("zh");
  expect(detectLanguage(["en-GB", "de-DE"])).toBe("en");
  expect(detectLanguage([])).toBe("en");
});

// Traditional tags must land on the Traditional dictionary, never the
// Simplified one, and the first supported language in the list wins.
test("detects Traditional Chinese separately from Simplified", () => {
  expect(detectLanguage(["zh-TW"])).toBe("zh-TW");
  expect(detectLanguage(["zh-HK", "zh-CN"])).toBe("zh-TW");
  expect(detectLanguage(["zh-MO"])).toBe("zh-TW");
  expect(detectLanguage(["zh-Hant-TW"])).toBe("zh-TW");
  expect(detectLanguage(["ru-RU", "zh-TW"])).toBe("zh-TW");
  expect(detectLanguage(["en-US", "zh-TW"])).toBe("en");
});

// Japanese tags land on the Japanese dictionary. First supported wins, so a
// list that leads with English stays English even if Japanese follows.
test("detects Japanese from a language list", () => {
  expect(detectLanguage(["ja-JP"])).toBe("ja");
  expect(detectLanguage(["ja"])).toBe("ja");
  expect(detectLanguage(["ru-RU", "ja-JP"])).toBe("ja");
  expect(detectLanguage(["en-US", "ja-JP"])).toBe("en");
});

// Brazilian Portuguese: bare pt and pt-BR land on the Brazilian dictionary.
// European tags (pt-PT and friends) must NOT: Brazilian wording to a European
// reader is worse than the neutral English fallback.
test("detects Brazilian Portuguese, never European as Brazilian", () => {
  expect(detectLanguage(["pt-BR"])).toBe("pt-BR");
  expect(detectLanguage(["pt"])).toBe("pt-BR");
  expect(detectLanguage(["pt-PT"])).toBe("en");
  expect(detectLanguage(["pt-AO", "en-US"])).toBe("en");
  expect(detectLanguage(["ru-RU", "pt-BR"])).toBe("pt-BR");
  expect(detectLanguage(["en-US", "pt-BR"])).toBe("en");
});

// German: bare de and regional tags (de-DE, de-AT, de-CH) land on the German
// dictionary; first supported language wins as usual.
test("detects German from a language list", () => {
  expect(detectLanguage(["de-DE"])).toBe("de");
  expect(detectLanguage(["de"])).toBe("de");
  expect(detectLanguage(["de-AT"])).toBe("de");
  expect(detectLanguage(["de-CH"])).toBe("de");
  expect(detectLanguage(["ru-RU", "de-DE"])).toBe("de");
  expect(detectLanguage(["en-US", "de-DE"])).toBe("en");
});

// French: bare fr and regional tags (fr-FR, fr-CA, fr-BE) land on the French
// dictionary; first supported language wins as usual.
test("detects French from a language list", () => {
  expect(detectLanguage(["fr-FR"])).toBe("fr");
  expect(detectLanguage(["fr"])).toBe("fr");
  expect(detectLanguage(["fr-CA"])).toBe("fr");
  expect(detectLanguage(["fr-BE"])).toBe("fr");
  expect(detectLanguage(["de-DE", "fr-FR"])).toBe("de");
  expect(detectLanguage(["en-US", "fr-FR"])).toBe("en");
});

// Spanish: bare es and regional tags (es-ES, es-MX) land on the Spanish
// dictionary; first supported language wins as usual.
test("detects Spanish from a language list", () => {
  expect(detectLanguage(["es-ES"])).toBe("es");
  expect(detectLanguage(["es"])).toBe("es");
  expect(detectLanguage(["es-MX"])).toBe("es");
  expect(detectLanguage(["fr-FR", "es-ES"])).toBe("fr");
  expect(detectLanguage(["en-US", "es-ES"])).toBe("en");
});

// Korean: bare ko and ko-KR land on the Korean dictionary; first supported
// language wins as usual.
test("detects Korean from a language list", () => {
  expect(detectLanguage(["ko-KR"])).toBe("ko");
  expect(detectLanguage(["ko"])).toBe("ko");
  expect(detectLanguage(["es-ES", "ko-KR"])).toBe("es");
  expect(detectLanguage(["en-US", "ko-KR"])).toBe("en");
});
