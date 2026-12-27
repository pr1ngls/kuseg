"""Integration check for lab/workloads.yaml. Never confirms a policy change."""
import json
import os
from pathlib import Path
import subprocess
import unittest
from urllib.request import build_opener, HTTPRedirectHandler, ProxyHandler, Request

LAB = {"context": "kind-kuseg-lab", "namespace": "kuseg-test"}
API = "http://127.0.0.1:8088/api/"
PREFIX = "kuseg-test/Deployment/"


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def post(path, body):
    headers = {"Content-Type": "application/json"}
    if path == "cluster/plan":
        token = Path(os.environ["KUSEG_WRITE_TOKEN_FILE"]).read_text().strip()
        headers["Authorization"] = "Bearer " + token
    request = Request(API + path, json.dumps(body).encode(), headers)
    with build_opener(ProxyHandler({}), NoRedirect()).open(request, timeout=30) as response:
        return json.load(response)


def connection(edge):
    return edge["from"], edge["to"], edge["port"], edge["protocol"]


class LabTest(unittest.TestCase):
    def setUp(self):
        self.snapshot = post("cluster/snapshot", LAB)
        self.assertEqual(self.snapshot["policies"], [], "Expected an isolated baseline")
        self.assertEqual({n["name"] for n in self.snapshot["nodes"]}, {"api", "web", "guest"})
        self.draft = next(
            d["policy"] for finding in self.snapshot["review"]["findings"]
            if finding["direction"] == "ingress" for d in finding["drafts"]
            if d["node"] == PREFIX + "api"
        )

    def test_service_discovery(self):
        profile = self.snapshot["profiles"][PREFIX + "api"]
        self.assertEqual((profile["role"], profile["status"]), ("API", "supported"))
        self.assertEqual(profile["services"], [
            {"name": "api", "protocol": "TCP", "port": 8080, "target": 8080},
        ])
        self.assertIn("observations", self.snapshot, "Expected a fresh conntrack sample")
        clients = {f["edge"]["from"] for f in self.snapshot["observations"]["flows"]
                   if f["tracked"] and f["edge"]["to"] == PREFIX + "api"}
        self.assertEqual(clients, {PREFIX + "web", PREFIX + "guest"})

    def test_recent_http_requests(self):
        config = Path.home() / ".config/kuseg/lab/config"
        for client in ("web", "guest"):
            with self.subTest(client=client):
                result = subprocess.run([
                    "kubectl", "--kubeconfig", str(config), "--context", LAB["context"],
                    "-n", LAB["namespace"], "logs", "deployment/" + client,
                    "--since=30s", "--tail=1",
                ], check=True, stdout=subprocess.PIPE, text=True, timeout=30)
                self.assertEqual(result.stdout.strip(), client + " -> api:8080 OK")

    def test_observed_dependencies(self):
        web = (PREFIX + "web", PREFIX + "api", 8080, "TCP")
        guest = (PREFIX + "guest", PREFIX + "api", 8080, "TCP")
        self.assertEqual({connection(e) for e in self.snapshot["edges"]}, {web})
        model = self.snapshot["modelId"]
        traffic = post("traffic", {"snapshot": model})
        self.assertEqual(traffic["source"], "conntrack", traffic.get("warnings"))
        edges = [f["edge"] for f in traffic["flows"] if f["tracked"] > 0]
        self.assertEqual({connection(e) for e in edges}, {web, guest})
        metadata = {k: self.draft["metadata"][k] for k in ("name", "namespace")}
        report = post("reachability", {
            "snapshot": model, "edges": edges, "policies": self.snapshot["policies"],
            "changes": [{"metadata": metadata, "spec": self.draft["spec"]}],
        })
        rows = {connection(row["edge"]): row for row in report["rows"]}
        self.assertEqual(report["dependencies"]["before"]["allowed"], 2)
        self.assertEqual(rows[web]["after"]["allowed"], 1)
        self.assertEqual(rows[guest]["lost"], 1)

    @unittest.skipUnless(os.getenv("KUSEG_WRITE_TOKEN_FILE"), "No token file for server dry-run")
    def test_server_dry_run(self):
        plan = post("cluster/plan", {
            **LAB, "generated": True, "name": self.draft["metadata"]["name"],
            "spec": self.draft["spec"],
        })
        self.assertEqual(plan["action"], "create")
        self.assertIsNone(plan["before"])
        self.assertEqual(plan["after"], self.draft["spec"])
        self.assertEqual(post("cluster/snapshot", LAB)["policies"], [])


if __name__ == "__main__":
    unittest.main(verbosity=2)
