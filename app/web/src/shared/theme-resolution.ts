import type { ResolvedTheme, ThemePreference } from "./types";

export const isThemePreference = (value: unknown): value is ThemePreference => value === "system" || value === "light" || value === "dark";

export function resolveTheme(preference: ThemePreference, systemDark: boolean): ResolvedTheme {
  return preference === "system" ? systemDark ? "dark" : "light" : preference;
}
