import { describe, expect, it } from "vitest";
import { dashboardErrorMessage } from "./dashboard-error";
import { translate } from "./i18n";

describe("dashboard empty-state messages", () => {
  it("explains an offline tunnel", () => {
    expect(dashboardErrorMessage("clientapp: dashboard: pathsel: offline")).toContain("连接服务端后");
  });
  it.each([
    "clientapp: server is too old or the prometheus target is missing",
    "unknown target", "unknown method Dashboard", "method Dashboard not found",
  ])("explains incompatible servers: %s", error => {
    expect(dashboardErrorMessage(error)).toContain("请更新服务端");
  });
  it("keeps unexpected failures recoverable", () => {
    expect(dashboardErrorMessage("metrics: Prometheus unavailable")).toContain("重试");
  });
  it("localizes dashboard failures", () => {
    expect(dashboardErrorMessage("unknown target", key => translate("en", key))).toBe("The server is outdated or its metrics endpoint is missing. Update the server.");
  });
});
