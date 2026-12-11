export function dashboardErrorMessage(error: string, t: (key: string) => string = key => key): string {
  if (/too old|prometheus target|unknown target|unknown method|method.*not found|bound method.*missing/i.test(error)) {
    return t("服务端版本过旧或缺少指标通道，请更新服务端。");
  }
  if (/offline|not connected|closed network|session closed/i.test(error)) return t("连接服务端后，即可查看代码索引与用量。");
  return t("暂时无法读取指标，请稍后重试。");
}
