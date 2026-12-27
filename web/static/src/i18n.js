import i18next from "i18next";
import LanguageDetector from "i18next-browser-languagedetector";
import en from "@locales/en.json";
import { reloadOnStaleAssetError } from "@/utils/stale-asset-recovery.mjs";

// English is the fallback, so it is part of the main bundle. The other
// languages are loaded when they are used.
export const languages = {
  en: { name: "English" },
  de: { name: "Deutsch", load: () => import("@locales/de.json") },
  fr: { name: "Français", load: () => import("@locales/fr.json") },
  it: { name: "Italiano", load: () => import("@locales/it.json") },
  "zh-CN": { name: "中文", load: () => import("@locales/zh_cn.json") },
  sv: { name: "Svenska", load: () => import("@locales/sv.json") },
  sr: { name: "Српски (ћирилица)", load: () => import("@locales/sr.json") },
  "sr-Latn": { name: "Srpski (latinica)", load: () => import("@locales/sr-Latn.json") },
  ru: { name: "Русский", load: () => import("@locales/ru.json") },
  ar: { name: "العربية", load: () => import("@locales/ar.json") },
};

const localeLoader = {
  type: "backend",
  read(language, namespace, callback) {
    // Also called for codes without a file of their own, such as de-AT.
    const load = languages[language]?.load;
    if (!load) {
      callback(null, {});
      return;
    }
    load().then(
      (locale) => callback(null, locale.default),
      (error) => {
        reloadOnStaleAssetError(error);
        callback(error);
      },
    );
  },
};

// Resolves once the detected language is loaded.
export const i18nReady = i18next.use(LanguageDetector).use(localeLoader).init({
  detection: {
    lookupLocalStorage: "atvloadly-language",
    order: ["querystring", "localStorage", "cookie", "sessionStorage", "navigator", "htmlTag"],
    convertDetectedLanguage: (lang) => lang === "zh" ? "zh-CN" : lang,
  },
  fallbackLng: "en",
  // Translations are rendered as text (Vue interpolation, toasts), which
  // escapes them already: escaping here would show entities like &#39;.
  interpolation: {
    escapeValue: false,
  },
  partialBundledLanguages: true,
  resources: {
    en: { translation: en },
  },
});

export default i18next;
