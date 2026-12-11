"""Generates ./dashboards/icontext.json. Run `python -B build_dashboards.py`.

The local dashboard includes codebase paths.
"""
import json
from pathlib import Path

OUT = Path(__file__).resolve().parent / "dashboards"
DS = {"type": "prometheus", "uid": "prometheus"}
UP = [{"type": "value", "options": {"0": {"text": "离线", "color": "red"}, "1": {"text": "在线", "color": "green"}}}]
UP_STEPS = [{"color": "red", "value": None}, {"color": "green", "value": 1}]
SEARCH = 'milvus_proxy_req_count{function_name=~"Search|HybridSearch",status="total"}'
PATH_INFO = "clamp(max by (collection_name, codebase_path) (icontext_collection_rows), 1, 1)"
KINDS = [("Embedding 请求", "requests"), ("嵌入代码块", "texts"), ("Token", "tokens"), ("代码搜索", "searches")]


class Board:
    def __init__(self):
        self.panels = []

    def add(self, panel):
        panel["id"] = len(self.panels) + 1
        self.panels.append(panel)

    def row(self, title, y):
        self.add({"type": "row", "title": title, "collapsed": False, "panels": [],
                  "gridPos": {"h": 1, "w": 24, "x": 0, "y": y}})

    def stat(self, title, expr, x, y, w, unit="locale", decimals=0, up=False, desc=""):
        self.add({
            "type": "stat", "title": title, "description": desc, "datasource": DS,
            "gridPos": {"h": 4, "w": w, "x": x, "y": y}, "targets": [target(expr, instant=True)],
            "options": {"reduceOptions": {"calcs": ["lastNotNull"], "fields": "", "values": False},
                        "colorMode": "background" if up else "value", "graphMode": "none",
                        "textMode": "value", "justifyMode": "center", "orientation": "auto"},
            "fieldConfig": {"defaults": {
                "unit": unit, "decimals": decimals, "noValue": "-", "mappings": UP if up else [],
                "color": {"mode": "thresholds"},
                "thresholds": {"mode": "absolute", "steps": UP_STEPS if up else [{"color": "blue", "value": None}]}},
                "overrides": []}})

    def timeseries(self, title, targets, x, y, w, unit, h=8, legend=True):
        self.add({
            "type": "timeseries", "title": title, "datasource": DS,
            "gridPos": {"h": h, "w": w, "x": x, "y": y}, "targets": targets,
            "options": {"legend": {"displayMode": "list", "placement": "bottom", "showLegend": legend},
                        "tooltip": {"mode": "multi", "sort": "desc"}},
            "fieldConfig": {"defaults": {
                "unit": unit, "min": 0, "color": {"mode": "palette-classic"},
                "custom": {"drawStyle": "line", "lineWidth": 2, "fillOpacity": 10, "showPoints": "never", "spanNulls": True}},
                "overrides": []}})

    def text(self, content, x, y, w, h):
        self.add({"type": "text", "title": "", "gridPos": {"h": h, "w": w, "x": x, "y": y},
                  "options": {"mode": "markdown", "content": content}})

    def dashboard(self, uid, title):
        return {"uid": uid, "title": title, "tags": ["icontext"], "timezone": "browser", "editable": False,
                "refresh": "10s", "time": {"from": "now-3h", "to": "now"}, "schemaVersion": 41, "version": 1,
                "graphTooltip": 1, "panels": self.panels, "templating": {"list": []}, "annotations": {"list": []}}


def target(expr, ref="A", legend=None, instant=False, fmt=None):
    t = {"refId": ref, "datasource": DS, "expr": expr, "range": not instant, "instant": instant}
    if legend:
        t["legendFormat"] = legend
    if fmt:
        t["format"] = fmt
    return t


def usage(kind):
    return f'icontext_usage_total{{kind="{kind}"}}'


def in_range(kind):
    u = usage(kind)
    return f"max(max_over_time({u}[$__range]) - min_over_time({u}[$__range]))"


def status_and_totals(b, y, with_ranges):
    """Shared top part: status row, all-time totals, optionally totals for the selected range. Returns next y."""
    b.row("状态", y)
    b.stat("Embedding 服务", 'up{job="tei"}', 0, y + 1, 3, unit="none", up=True)
    b.stat("Milvus", 'up{job="milvus"}', 3, y + 1, 3, unit="none", up=True)
    b.stat("已索引代码库", "count(icontext_collection_rows > 0)", 6, y + 1, 3)
    b.stat("代码块总数", "sum(icontext_collection_rows)", 9, y + 1, 3)
    b.stat("正在写入的代码库", "count(sum by (collection_name) (rate(milvus_proxy_insert_vectors_count[1m])) > 0) or vector(0)",
           12, y + 1, 3, desc="最近 1 分钟内有新代码块写入的代码库数")
    b.stat("实时 token 吞吐", "sum(rate(te_request_input_length_sum[1m]))", 15, y + 1, 3, unit="suffix: tok/s")
    b.stat("排队请求", "sum(te_queue_size)", 18, y + 1, 3)
    b.stat("Embedding 延迟 p95", "histogram_quantile(0.95, sum by (le) (rate(te_request_duration_bucket[5m])))",
           21, y + 1, 3, unit="s", decimals=2, desc="最近 5 分钟")
    y += 5
    b.row("累计（监控开始以来，不受容器重启影响）", y)
    for i, (title, kind) in enumerate(KINDS):
        b.stat(title, f"max({usage(kind)})", i * 6, y + 1, 6)
    y += 5
    if with_ranges:
        b.row("所选时间范围内（右上角切换）", y)
        for i, (title, kind) in enumerate(KINDS):
            b.stat(title, in_range(kind), i * 6, y + 1, 6)
        y += 5
    return y


def realtime(b, y):
    b.row("实时", y)
    b.timeseries("Token 吞吐", [target("sum(rate(te_request_input_length_sum[$__rate_interval]))", legend="tokens/s")],
                 0, y + 1, 12, "suffix: tok/s")
    b.timeseries("调用次数（次/分钟）", [
        target("sum(rate(te_request_count[$__rate_interval])) * 60", legend="Embedding 请求"),
        target(f"sum(rate({SEARCH}[$__rate_interval])) * 60", ref="B", legend="代码搜索")], 12, y + 1, 12, "short")
    return y + 9


def full():
    b = Board()
    y = realtime(b, status_and_totals(b, 0, with_ranges=True))
    b.row("索引进度", y)
    b.timeseries("各代码库写入速度（块/秒）", [target(
        f"sum by (codebase_path) (rate(milvus_proxy_insert_vectors_count[$__rate_interval]) * on (collection_name) "
        f"group_left (codebase_path) {PATH_INFO})", legend="{{codebase_path}}")], 0, y + 1, 12, "short", h=10, legend=False)
    b.timeseries("各代码库已写入块数", [target("max by (codebase_path) (icontext_collection_rows)", legend="{{codebase_path}}")],
                 12, y + 1, 12, "short", h=10, legend=False)
    b.add({
        "type": "table", "title": "代码库列表", "datasource": DS, "gridPos": {"h": 20, "w": 24, "x": 0, "y": y + 11},
        "targets": [target("max by (codebase_path, collection_name) (icontext_collection_rows)", instant=True, fmt="table"),
                    target("sum by (collection_name) (rate(milvus_proxy_insert_vectors_count[1m]))", ref="B",
                           instant=True, fmt="table")],
        "transformations": [
            {"id": "merge", "options": {}},
            {"id": "organize", "options": {
                "excludeByName": {"Time": True},
                "indexByName": {"codebase_path": 0, "Value #A": 1, "Value #B": 2, "collection_name": 3},
                "renameByName": {"codebase_path": "代码库路径", "Value #A": "代码块数", "Value #B": "写入速度（块/秒）",
                                 "collection_name": "Milvus collection"}}}],
        "options": {"showHeader": True, "sortBy": [{"displayName": "代码库路径", "desc": False}], "cellHeight": "sm"},
        "fieldConfig": {"defaults": {"custom": {"align": "auto"}, "noValue": "0"},
                        "overrides": [{"matcher": {"id": "byName", "options": "写入速度（块/秒）"},
                                       "properties": [{"id": "decimals", "value": 1}]}]}})
    return b.dashboard("icontext", "IContext")


if __name__ == "__main__":
    board = full()
    (OUT / "icontext.json").write_text(json.dumps(board, ensure_ascii=False, indent=2), encoding="utf-8")
    print("icontext.json", len(board["panels"]), "panels")
