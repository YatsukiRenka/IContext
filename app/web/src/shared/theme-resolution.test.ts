import { describe, expect, it } from "vitest";
import { isThemePreference, resolveTheme } from "./theme-resolution";

describe("theme resolution", () => {
  it("follows the current system media query", () => {
    expect(resolveTheme("system", false)).toBe("light");
    expect(resolveTheme("system", true)).toBe("dark");
    expect(resolveTheme("system", false)).toBe("light");
  });

  it.each([true, false])("honors explicit preferences when system dark is %s", systemDark => {
    expect(resolveTheme("light", systemDark)).toBe("light");
    expect(resolveTheme("dark", systemDark)).toBe("dark");
  });

  it("accepts only persisted theme choices", () => {
    for (const value of ["system", "light", "dark"]) expect(isThemePreference(value)).toBe(true);
    for (const value of [null, undefined, "", "auto", "LIGHT", 1]) expect(isThemePreference(value)).toBe(false);
  });
});
