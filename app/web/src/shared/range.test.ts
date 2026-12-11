import { describe, expect, it } from "vitest";
import { rangeSeconds, rangeToStep } from "./range";
import type { DashboardRange } from "./types";

describe("dashboard range steps", () => {
  it.each<[DashboardRange, number, number]>([
    ["1h", 3600, 30], ["6h", 21600, 180], ["24h", 86400, 720], ["7d", 604800, 5040],
  ])("keeps %s at about 120 intervals", (range, seconds, step) => {
    expect(rangeSeconds[range]).toBe(seconds);
    expect(rangeToStep(range)).toBe(step);
    expect(seconds / step).toBe(120);
  });
});
