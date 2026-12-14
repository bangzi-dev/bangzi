import { en } from "./i18n/en";
import { zh } from "./i18n/zh";
import { zhTW } from "./i18n/zh-TW";
import { ja } from "./i18n/ja";
import { ptBR } from "./i18n/pt-BR";
import { de } from "./i18n/de";
import { fr } from "./i18n/fr";
import { es } from "./i18n/es";
import { ko } from "./i18n/ko";
import { ru } from "./i18n/ru";

export type TranslationKey = keyof typeof en;

// Base keys for plural families: "overview.monitorCount" for the
// ".one"/" .other" (and optionally ".few"/".many") forms in each dictionary.
// translate() accepts them together with a numeric `count` param.
export type PluralKey = {
  [K in TranslationKey]: K extends `${infer Base}.one` ? Base : never;
}[TranslationKey];

export type Language = "en" | "zh" | "zh-TW" | "ja" | "pt-BR" | "de" | "fr" | "es" | "ko" | "ru";

// "zh" is Simplified Chinese (the dictionary above); "zh-TW" is Traditional
// Chinese as used in Taiwan. Hong Kong and Macau tags resolve to zh-TW.
// "ja" is Japanese; "ja" and "ja-JP" tags resolve to it.
// "pt-BR" is Brazilian Portuguese; bare "pt" resolves to it as well.
// European tags (pt-PT and friends) are deliberately *not* mapped: Brazilian
// wording would read wrong to a European reader, so they fall back to English.
// "de" is German; "de" and regional tags (de-DE, de-AT, de-CH) resolve to it.
// "fr" is French; "fr" and regional tags (fr-FR, fr-CA, fr-BE) resolve to it.
// "es" is Spanish; "es" and regional tags (es-ES, es-MX) resolve to it.
// "ko" is Korean; "ko" and "ko-KR" tags resolve to it. Korean has one
// plural category, so the .one/.other pairs carry identical text.
// "ru" is Russian; "ru" and "ru-RU" tags resolve to it. Russian needs the
// .few/.many forms (see translate()).
// The Intl locale each language formats dates and numbers with.
export const LANGUAGE_LOCALES: Record<Language, string> = {
  en: "en-US",
  zh: "zh-CN",
  "zh-TW": "zh-TW",
  ja: "ja-JP",
  "pt-BR": "pt-BR",
  de: "de-DE",
  fr: "fr-FR",
  es: "es-ES",
  ko: "ko-KR",
  ru: "ru-RU",
};

// The languages the console offers, in menu order. Names are written in the
// language itself, so they need no dictionary entry.
export const LANGUAGES: ReadonlyArray<{ code: Language; name: string }> = [
  { code: "en", name: "English" },
  { code: "zh", name: "简体中文" },
  { code: "zh-TW", name: "繁體中文（台灣）" },
  { code: "ja", name: "日本語" },
  { code: "pt-BR", name: "Português (Brasil)" },
  { code: "de", name: "Deutsch" },
  { code: "fr", name: "Français" },
  { code: "es", name: "Español" },
  { code: "ko", name: "한국어" },
  { code: "ru", name: "Русский" },
];

const DICTIONARIES: Record<Language, Record<TranslationKey, string>> = {
  en,
  zh,
  "zh-TW": zhTW,
  ja,
  "pt-BR": ptBR,
  de,
  fr,
  es,
  ko,
  ru,
};

// Every key, for tests that must cover all dictionaries rather than a sample.
export const TRANSLATION_KEYS = Object.keys(en) as TranslationKey[];

// The first language in the list that bangzi ships wins, which is how a
// browser reporting [fr-FR, zh-TW] ends up in English. A Traditional tag
// (zh-TW, zh-HK, zh-MO or a Hant script tag) must never land on the
// Simplified dictionary: the script difference is visible on every string.
export function detectLanguage(languages: readonly string[]): Language {
  for (const language of languages) {
    const tag = language.toLowerCase();
    const [base, region] = tag.split("-");
    if (base === "zh" && (region === "tw" || region === "hk" || region === "mo" || tag.includes("hant"))) {
      return "zh-TW";
    }
    if (tag.startsWith("zh")) return "zh";
    if (tag.startsWith("ja")) return "ja";
    // Bare "pt" and Brazilian tags land on pt-BR. European tags (pt-PT,
    // pt-AO, pt-MZ, ...) fall through to English: serving Brazilian wording
    // to a European reader is worse than the neutral fallback.
    if (tag === "pt" || tag.startsWith("pt-br")) return "pt-BR";
    if (tag.startsWith("de")) return "de";
    if (tag.startsWith("fr")) return "fr";
    if (tag.startsWith("es")) return "es";
    if (tag.startsWith("ko")) return "ko";
    if (tag.startsWith("ru")) return "ru";
    if (tag.startsWith("en")) return "en";
  }
  return "en";
}

// A language preference is what the console stores: a concrete language, or
// "auto" to follow the browser's language list. The stored preference and
// the resolved language are separate values on purpose: persisting the
// resolved language would freeze the first detection as if the user had
// chosen it, and there would be no way back to automatic.
export type LanguagePreference = Language | "auto";

export function parseLanguagePreference(value: string | null | undefined): LanguagePreference {
  if (value === "auto") return "auto";
  if (value && LANGUAGES.some((option) => option.code === value)) return value as Language;
  return "auto";
}

// Resolves a preference against a browser language list: "auto" detects
// from the list, a concrete language always wins over it.
export function resolveLanguagePreference(preference: LanguagePreference, languages: readonly string[]): Language {
  return preference === "auto" ? detectLanguage(languages) : preference;
}

// Plural forms: a base key like "overview.monitorCount" with a numeric
// `count` param selects the category Intl.PluralRules reports for the
// language (one / few / many / other), falling back to ".other" when the
// dictionary has no such form. Languages with richer rules (Russian) add
// .few/.many entries; the binary languages keep working unchanged because
// their only categories are one/other. Direct ".one"/" .other" keys (and
// keys without a numeric count) bypass selection entirely.
const pluralRulesCache = new Map<Language, Intl.PluralRules>();
function pluralCategory(language: Language, count: number): string {
  let rules = pluralRulesCache.get(language);
  if (!rules) {
    rules = new Intl.PluralRules(LANGUAGE_LOCALES[language]);
    pluralRulesCache.set(language, rules);
  }
  return rules.select(count);
}

export function translate(
  language: Language,
  key: TranslationKey | PluralKey,
  params?: Record<string, string | number>,
): string {
  let template = DICTIONARIES[language][key as TranslationKey];
  const count = params?.count;
  if (typeof count === "number" && !/\.(one|other|few|many)$/.test(key)) {
    const category = pluralCategory(language, count);
    const pluralKey = `${key}.${category}` as TranslationKey;
    const fallbackKey = `${key}.other` as TranslationKey;
    template = DICTIONARIES[language][pluralKey] ?? DICTIONARIES[language][fallbackKey] ?? template;
  }
  if (!params) return template;
  return template.replace(/\{(\w+)\}/g, (match, name: string) =>
    Object.hasOwn(params, name) ? String(params[name]) : match,
  );
}
