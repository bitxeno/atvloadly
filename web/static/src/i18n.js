import i18next from "i18next";
import LanguageDetector from "i18next-browser-languagedetector";
import en from "@locales/en.json";
import de from "@locales/de.json";
import fr from "@locales/fr.json";
import it from "@locales/it.json";
import zh_cn from "@locales/zh_cn.json";
import sv from "@locales/sv.json";
import sr from "@locales/sr.json";
import srLatn from "@locales/sr-Latn.json";
import ru from "@locales/ru.json";
import ar from "@locales/ar.json";

i18next.use(LanguageDetector).init({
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
  resources: {
    en: {
      name: "English",
      translation: en,
    },
    de: {
      name: "Deutsch",
      translation: de,
    },
    fr: {
      name: "Français",
      translation: fr,
    },
    it: {
      name: "Italiano",
      translation: it,
    },
    "zh-CN": {
      name: "中文",
      translation: zh_cn,
    },
    sv: {
      name: "Svenska",
      translation: sv,
    },
    sr: {
      name: "Српски (ћирилица)",
      translation: sr,
    },
    "sr-Latn": {
      name: "Srpski (latinica)",
      translation: srLatn,
    },
    ru: {
      name: "Русский",
      translation: ru,
    },
    ar: {
      name: "العربية",
      translation: ar,
    },
  },
});

export default i18next;
