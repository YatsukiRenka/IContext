"""Prometheus exporter for the IContext dashboard (serves :9200/metrics).

On every scrape it
- lists the claude-context collections in Milvus with their codebase path and row count, and
- keeps all-time totals of embedding requests, texts, tokens and code searches. TEI and Milvus
  counters reset when their containers restart; these totals do not. State lives in /data/totals.json.

Env: MILVUS_URL (REST base), MILVUS_TOKEN (user:password), MILVUS_METRICS, TEI_METRICS (metrics URLs).
"""
import json
import os
import re
import time
import urllib.request
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

MILVUS_URL = os.environ["MILVUS_URL"].rstrip("/")
MILVUS_TOKEN = os.environ["MILVUS_TOKEN"]
SOURCES = {"tei": os.environ["TEI_METRICS"], "milvus": os.environ["MILVUS_METRICS"]}
STATE_FILE = Path("/data/totals.json")
COLLECTION_CACHE_SECONDS = 15
SEARCH_LABELS = re.compile(r'function_name="(Search|HybridSearch)".*status="total"')
# total kind -> (source, metric, label filter); every matching series is summed
TOTALS = {
    "requests": ("tei", "te_request_count", None),
    "texts": ("tei", "te_embed_count", None),
    "tokens": ("tei", "te_request_input_length_sum", None),
    "searches": ("milvus", "milvus_proxy_req_count", SEARCH_LABELS),
}
SAMPLE = re.compile(r"^([a-zA-Z_:][\w:]*)(\{[^}]*\})?\s+(\S+)")

opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
collections_cache = {"at": 0.0, "lines": []}


def load_state():
    try:
        return json.loads(STATE_FILE.read_text())
    except FileNotFoundError:
        return {"totals": {}, "last": {}}


def save_state(state):
    tmp = STATE_FILE.with_suffix(".tmp")
    tmp.write_text(json.dumps(state))
    os.replace(tmp, STATE_FILE)


def samples(text, metric, label_filter):
    for line in text.splitlines():
        m = SAMPLE.match(line)
        if m and m.group(1) == metric and (label_filter is None or label_filter.search(m.group(2) or "")):
            yield metric + (m.group(2) or ""), float(m.group(3))


def update_totals(state):
    """Adds counter growth since the last scrape; a counter below its last value means a restart."""
    up, texts = {}, {}
    for source, url in SOURCES.items():
        try:
            texts[source] = opener.open(url, timeout=5).read().decode()
            up[source] = 1
        except OSError as e:
            print(f"{source} metrics: {e}", flush=True)
            up[source] = 0
    for kind, (source, metric, label_filter) in TOTALS.items():
        for key, value in samples(texts.get(source, ""), metric, label_filter):
            last = state["last"].get(key)
            delta = value if last is None or value < last else value - last
            state["totals"][kind] = state["totals"].get(kind, 0.0) + delta
            state["last"][key] = value
    save_state(state)
    return up


def milvus(path, body):
    req = urllib.request.Request(MILVUS_URL + path, json.dumps(body).encode(),
                                 {"Authorization": f"Bearer {MILVUS_TOKEN}", "Content-Type": "application/json"})
    reply = json.load(opener.open(req, timeout=10))
    if reply.get("code") != 0:
        raise RuntimeError(f"{path}: {reply.get('message')}")
    return reply["data"]


def label(value):
    return value.replace("\\", "\\\\").replace('"', '\\"').replace("\n", "\\n")


def row_count(name):
    """count(*) is exact; get_stats lags behind unflushed rows and ignores deletes, so it is only a fallback."""
    try:
        return milvus("/v2/vectordb/entities/query",
                      {"collectionName": name, "filter": "", "outputFields": ["count(*)"]})[0]["count(*)"]
    except (RuntimeError, IndexError, KeyError):  # e.g. collection not loaded
        return milvus("/v2/vectordb/collections/get_stats", {"collectionName": name}).get("rowCount", 0)


def collection_lines():
    if time.time() - collections_cache["at"] < COLLECTION_CACHE_SECONDS:
        return collections_cache["lines"]
    lines = []
    try:
        for name in milvus("/v2/vectordb/collections/list", {}):
            info = milvus("/v2/vectordb/collections/describe", {"collectionName": name})
            rows = row_count(name)
            path = (info.get("description") or "").removeprefix("codebasePath:")
            lines.append(f'icontext_collection_rows{{collection_name="{label(name)}",codebase_path="{label(path)}"}} {rows}')
        lines.append("icontext_milvus_api_up 1")
    except (OSError, RuntimeError, ValueError) as e:
        print(f"milvus api: {e}", flush=True)
        lines = ["icontext_milvus_api_up 0"]
    collections_cache.update(at=time.time(), lines=lines)
    return lines


def render(state):
    up = update_totals(state)
    out = ["# TYPE icontext_usage_total counter"]
    out += [f'icontext_usage_total{{kind="{k}"}} {state["totals"].get(k, 0.0):.0f}' for k in TOTALS]
    out.append("# TYPE icontext_source_up gauge")
    out += [f'icontext_source_up{{source="{s}"}} {v}' for s, v in up.items()]
    out.append("# TYPE icontext_collection_rows gauge")
    out += collection_lines()
    return "\n".join(out) + "\n"


class Handler(BaseHTTPRequestHandler):
    state = load_state()

    def do_GET(self):
        if self.path != "/metrics":
            self.send_error(404)
            return
        body = render(self.state).encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/plain; version=0.0.4")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


if __name__ == "__main__":
    HTTPServer(("0.0.0.0", 9200), Handler).serve_forever()
