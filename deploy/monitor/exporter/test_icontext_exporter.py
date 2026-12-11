"""Unit tests for icontext_exporter (stdlib only): python -I -m unittest discover -s deploy/monitor/exporter"""
import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

os.environ.update(MILVUS_URL="http://milvus", MILVUS_TOKEN="u:p",
                  MILVUS_METRICS="http://milvus/metrics", TEI_METRICS="http://tei/metrics")
sys.path.insert(0, str(Path(__file__).parent))
import icontext_exporter as ex  # noqa: E402


def tei(requests_batch, requests_single, texts, tokens):
    return (f'te_request_count{{method="batch"}} {requests_batch}\n'
            f'te_request_count{{method="single"}} {requests_single}\n'
            f"te_embed_count {texts}\nte_request_input_length_sum {tokens}\n"
            f"te_request_input_length_count {texts}\n")


def milvus(searches_a, searches_b=0, inserts=99):
    return (f'milvus_proxy_req_count{{collection_name="a",function_name="HybridSearch",status="total"}} {searches_a}\n'
            f'milvus_proxy_req_count{{collection_name="a",function_name="HybridSearch",status="success"}} {searches_a}\n'
            f'milvus_proxy_req_count{{collection_name="b",function_name="Search",status="total"}} {searches_b}\n'
            f'milvus_proxy_req_count{{collection_name="a",function_name="Insert",status="total"}} {inserts}\n')


class FakeOpener:
    def __init__(self):
        self.pages = {}

    def open(self, url, timeout=None):
        page = self.pages.get(url)
        if page is None:
            raise OSError("connection refused")
        return mock.Mock(read=lambda: page.encode())


class TotalsTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        patcher = mock.patch.object(ex, "STATE_FILE", Path(self.tmp.name) / "totals.json")
        patcher.start()
        self.addCleanup(patcher.stop)
        self.opener = FakeOpener()
        patcher = mock.patch.object(ex, "opener", self.opener)
        patcher.start()
        self.addCleanup(patcher.stop)
        self.state = ex.load_state()

    def scrape(self, tei_page, milvus_page):
        self.opener.pages = {ex.SOURCES["tei"]: tei_page, ex.SOURCES["milvus"]: milvus_page}
        return ex.update_totals(self.state)

    def totals(self):
        return {k: self.state["totals"].get(k, 0) for k in ex.TOTALS}

    def test_first_scrape_counts_everything_since_container_start(self):
        self.scrape(tei(2, 3, 50, 1000), milvus(4, 1))
        self.assertEqual(self.totals(), {"requests": 5, "texts": 50, "tokens": 1000, "searches": 5})

    def test_later_scrapes_add_only_growth(self):
        self.scrape(tei(2, 3, 50, 1000), milvus(4))
        self.scrape(tei(4, 3, 70, 1500), milvus(6))
        self.assertEqual(self.totals(), {"requests": 7, "texts": 70, "tokens": 1500, "searches": 6})

    def test_counter_reset_after_restart_keeps_totals(self):
        self.scrape(tei(10, 0, 100, 5000), milvus(8))
        self.scrape(tei(1, 0, 5, 200), milvus(2))  # both containers restarted
        self.assertEqual(self.totals(), {"requests": 11, "texts": 105, "tokens": 5200, "searches": 10})

    def test_source_down_changes_nothing_and_recovers(self):
        self.scrape(tei(1, 1, 10, 100), milvus(1))
        self.opener.pages = {ex.SOURCES["milvus"]: milvus(1)}
        self.assertEqual(ex.update_totals(self.state), {"tei": 0, "milvus": 1})
        self.assertEqual(self.totals()["tokens"], 100)
        self.scrape(tei(2, 1, 20, 300), milvus(1))
        self.assertEqual(self.totals()["tokens"], 300)

    def test_only_search_totals_are_counted(self):
        self.scrape(tei(0, 0, 0, 0), milvus(searches_a=3, searches_b=2, inserts=500))
        self.assertEqual(self.totals()["searches"], 5)

    def test_state_survives_exporter_restart(self):
        self.scrape(tei(2, 3, 50, 1000), milvus(4))
        self.state = ex.load_state()
        self.scrape(tei(2, 3, 60, 1100), milvus(4))
        self.assertEqual(self.totals(), {"requests": 5, "texts": 60, "tokens": 1100, "searches": 4})


class CollectionsTest(unittest.TestCase):
    def test_label_escapes_windows_paths_and_quotes(self):
        self.assertEqual(ex.label('D:\\Work\\a"b'), 'D:\\\\Work\\\\a\\"b')

    def test_row_count_prefers_exact_count(self):
        with mock.patch.object(ex, "milvus", return_value=[{"count(*)": 42}]) as call:
            self.assertEqual(ex.row_count("c"), 42)
            self.assertIn("entities/query", call.call_args[0][0])

    def test_row_count_falls_back_to_stats_when_query_fails(self):
        def fake(path, body):
            if "query" in path:
                raise RuntimeError("collection not loaded")
            return {"rowCount": 7}
        with mock.patch.object(ex, "milvus", side_effect=fake):
            self.assertEqual(ex.row_count("c"), 7)

    def test_collection_lines_report_api_down(self):
        with mock.patch.object(ex, "milvus", side_effect=OSError("refused")), \
                mock.patch.dict(ex.collections_cache, {"at": 0.0, "lines": []}):
            self.assertEqual(ex.collection_lines(), ["icontext_milvus_api_up 0"])


if __name__ == "__main__":
    unittest.main()
