import type { DashboardRange } from "./types";

export const rangeSeconds: Record<DashboardRange, number> = { "1h": 3600, "6h": 21600, "24h": 86400, "7d": 604800 };
export const rangeToStep = (range: DashboardRange) => rangeSeconds[range] / 120;
