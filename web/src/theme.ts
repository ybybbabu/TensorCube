export const THEME_STORAGE_KEY = "preferences.theme";

export const themes = [
  { id: "blue-purple", label: "蓝紫色" },
  { id: "blue-purple-dark", label: "蓝紫色-暗" },
  { id: "blue-yellow", label: "蓝黄色" },
  { id: "light-blue", label: "淡蓝色" },
] as const;

export type ThemeId = (typeof themes)[number]["id"];

export const DEFAULT_THEME: ThemeId = "blue-purple";

export function isThemeId(value: string | null): value is ThemeId {
  return themes.some((theme) => theme.id === value);
}

export function readStoredTheme(): ThemeId {
  const storedTheme = window.localStorage.getItem(THEME_STORAGE_KEY);
  return isThemeId(storedTheme) ? storedTheme : DEFAULT_THEME;
}
