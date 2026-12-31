import { describe, expect, it } from "vitest";
import { formatBuild, formatCompact, formatDecimal, formatNumber, formatVersionLabel } from "./format";
import { translate } from "./i18n";

describe("Chinese number formatting", () => {
  it.each([
    [0, "0"], [9999, "9,999"], [10000, "1万"], [31581, "3.16万"],
    [8427600, "842.8万"], [39699000, "3,970万"], [99999999, "1亿"], [100000000, "1亿"],
    [123456789, "1.23亿"], [123456789000, "1,234.6亿"],
  ])("formats %s as %s", (value, expected) => {
    expect(formatCompact(value)).toBe(expected);
  });

  it.each([NaN, Infinity, -Infinity, -1])("shows unavailable for %s", value => {
    expect(formatCompact(value)).toBe("—");
    expect(formatNumber(value)).toBe("—");
  });

  it("keeps integer grouping and useful decimal precision", () => {
    expect(formatNumber(31581)).toBe("31,581");
    expect(formatNumber(2.6)).toBe("3");
    expect(formatDecimal(2.45, 1)).toBe("2.5");
    expect(formatDecimal(1.23456, 3)).toBe("1.235");
    expect(formatDecimal(NaN)).toBe("—");
  });

  it("uses English formatting when requested", () => {
    expect(formatNumber(31581, "en")).toBe("31,581");
    expect(formatCompact(1234567, "en")).not.toContain("万");
  });
});

describe("build labels", () => {
  it("shows UTC build ids in local time", () => {
    const local = new Date(Date.UTC(2026, 11, 8, 3, 40, 0));
    const pad = (value: number) => String(value).padStart(2, "0");
    const expected = `${local.getFullYear()}-${pad(local.getMonth() + 1)}-${pad(local.getDate())} ${pad(local.getHours())}:${pad(local.getMinutes())}`;
    expect(formatBuild("20261208.034000")).toBe(expected);
  });

  it("crosses midnight with the offset", () => {
    const label = formatBuild("20261208.235900");
    const local = new Date(Date.UTC(2026, 11, 8, 23, 59, 0));
    expect(label.startsWith(`${local.getFullYear()}-12-${String(local.getDate()).padStart(2, "0")}`)).toBe(true);
  });

  it("leaves unknown values unchanged", () => {
    expect(formatBuild("dev")).toBe("dev");
    expect(formatBuild("")).toBe("");
  });

  it("localizes stamped build labels without altering plain versions", () => {
    const enT = (key: string) => translate("en", key);
    const zhT = (key: string) => translate("zh-CN", key);
    expect(formatVersionLabel("0.2.0 · 构建 2026-12-31 17:05", enT)).toBe("0.2.0 · Build 2026-12-31 17:05");
    expect(formatVersionLabel("0.2.0 · 构建 2026-12-31 17:05", zhT)).toBe("0.2.0 · 构建 2026-12-31 17:05");
    expect(formatVersionLabel("0.2.0 · Build 2026-12-31 17:05", zhT)).toBe("0.2.0 · 构建 2026-12-31 17:05");
    expect(formatVersionLabel("0.2.0", enT)).toBe("0.2.0");
    expect(formatVersionLabel("0.2.0-dev", enT)).toBe("0.2.0-dev");
  });
});
