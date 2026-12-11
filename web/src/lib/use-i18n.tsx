import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import {
  detectLanguage,
  LANGUAGE_LOCALES,
  translate,
  type Language,
  type PluralKey,
  type TranslationKey,
} from "./i18n";

const STORAGE_KEY = "bangzi.lang";

type I18n = {
  language: Language;
  locale: string;
  setLanguage: (language: Language) => void;
  t: (key: TranslationKey | PluralKey, params?: Record<string, string | number>) => string;
};

const I18nContext = createContext<I18n | null>(null);

function initialLanguage(): Language {
  try {
    const stored = localStorage.getItem(STORAGE_KEY);
    if (
      stored === "en" ||
      stored === "zh" ||
      stored === "zh-TW" ||
      stored === "ja" ||
      stored === "pt-BR" ||
      stored === "de" ||
      stored === "fr" ||
      stored === "es" ||
      stored === "ko" ||
      stored === "ru"
    )
      return stored;
  } catch {
    // Storage may be blocked; fall back to the browser preference.
  }
  return detectLanguage(navigator.languages ?? [navigator.language]);
}

export function I18nProvider({ children }: { children: ReactNode }) {
  const [language, setLanguage] = useState<Language>(initialLanguage);

  useEffect(() => {
    document.documentElement.lang = LANGUAGE_LOCALES[language];
    try {
      localStorage.setItem(STORAGE_KEY, language);
    } catch {
      // A missing preference is not worth failing the render for.
    }
  }, [language]);

  const value = useMemo<I18n>(
    () => ({
      language,
      locale: LANGUAGE_LOCALES[language],
      setLanguage,
      t: (key, params) => translate(language, key, params),
    }),
    [language],
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18n {
  const context = useContext(I18nContext);
  if (!context) throw new Error("useI18n must be used inside I18nProvider");
  return context;
}
