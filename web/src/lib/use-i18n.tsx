import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import {
  LANGUAGE_LOCALES,
  parseLanguagePreference,
  resolveLanguagePreference,
  translate,
  type Language,
  type LanguagePreference,
  type PluralKey,
  type TranslationKey,
} from "./i18n";

const STORAGE_KEY = "bangzi.lang";

type I18n = {
  // The language the UI actually renders in, resolved from the preference.
  language: Language;
  // What the user picked: a concrete language, or "auto" to follow the browser.
  preference: LanguagePreference;
  locale: string;
  setPreference: (preference: LanguagePreference) => void;
  t: (key: TranslationKey | PluralKey, params?: Record<string, string | number>) => string;
};

const I18nContext = createContext<I18n | null>(null);

function browserLanguages(): readonly string[] {
  return navigator.languages ?? [navigator.language];
}

function initialPreference(): LanguagePreference {
  try {
    return parseLanguagePreference(localStorage.getItem(STORAGE_KEY));
  } catch {
    // Storage may be blocked; following the browser needs no storage to work.
    return "auto";
  }
}

export function I18nProvider({ children }: { children: ReactNode }) {
  const [preference, setPreference] = useState<LanguagePreference>(initialPreference);
  const [systemLanguages, setSystemLanguages] = useState<readonly string[]>(browserLanguages);

  // "auto" must keep following the browser for as long as it stays selected,
  // so a languagechange re-resolves instead of freezing the first detection.
  useEffect(() => {
    const onLanguageChange = () => setSystemLanguages(browserLanguages());
    window.addEventListener("languagechange", onLanguageChange);
    return () => window.removeEventListener("languagechange", onLanguageChange);
  }, []);

  const language = resolveLanguagePreference(preference, systemLanguages);

  useEffect(() => {
    document.documentElement.lang = LANGUAGE_LOCALES[language];
  }, [language]);

  // Persist the preference, never the resolved language: storing the
  // resolved value would turn an automatic detection into a fixed choice.
  useEffect(() => {
    try {
      localStorage.setItem(STORAGE_KEY, preference);
    } catch {
      // A missing preference is not worth failing the render for.
    }
  }, [preference]);

  const value = useMemo<I18n>(
    () => ({
      language,
      preference,
      locale: LANGUAGE_LOCALES[language],
      setPreference,
      t: (key, params) => translate(language, key, params),
    }),
    [language, preference],
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18n {
  const context = useContext(I18nContext);
  if (!context) throw new Error("useI18n must be used inside I18nProvider");
  return context;
}
