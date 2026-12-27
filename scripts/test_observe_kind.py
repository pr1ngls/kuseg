import runpy
import unittest
from collections import Counter
from pathlib import Path

extract = runpy.run_path(str(Path(__file__).with_name("observe-kind.py")))["extract"]


class ConnectionTest(unittest.TestCase):
    def test_service_dnat_and_source_node(self):
        pods = {"10.1.1.1": ("node1", "web", "a"), "10.1.2.2": ("node2", "api", "b")}
        flow = ("ipv4 2 tcp 6 72 ESTABLISHED src=10.1.1.1 dst=10.96.5.1 sport=35432 dport=80 "
                "src=10.1.2.2 dst=10.1.1.1 sport=8080 dport=35432 [ASSURED]")
        outside = Counter()
        rows = list(extract([flow, flow.replace("[ASSURED]", "[UNREPLIED]")], "node1", pods, outside))
        self.assertEqual(rows, [dict(src="web", dst="api", srcUID="a", dstUID="b", port=8080, protocol="TCP")])
        self.assertFalse(list(extract([flow], "node2", pods, outside)))
        self.assertFalse(outside)
        external = flow.replace("10.1.1.1", "10.9.9.9").replace("ESTABLISHED", "TIME_WAIT")
        self.assertFalse(list(extract([external], "node2", pods, outside)))
        self.assertEqual(outside[("api", "b", "in", "TCP", 8080, "TIME_WAIT")], 1)
