export const LANGUAGE_STORAGE_KEY = "preferences.language";

export const languages = [
  { id: "zh-CN", label: "简体中文", htmlLang: "zh-CN" },
  { id: "en", label: "English", htmlLang: "en" },
] as const;

export type LanguageId = (typeof languages)[number]["id"];

export const DEFAULT_LANGUAGE: LanguageId = "zh-CN";

export function isLanguageId(value: string | null): value is LanguageId {
  return languages.some((language) => language.id === value);
}

export function readStoredLanguage(): LanguageId {
  const stored = window.localStorage.getItem(LANGUAGE_STORAGE_KEY);
  return isLanguageId(stored) ? stored : DEFAULT_LANGUAGE;
}
