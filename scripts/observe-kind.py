#!/usr/bin/env python3
"""Read one local kind cluster. No Docker socket or raw conntrack dump goes to KuSeg."""
import argparse
from collections import Counter
import datetime
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time


def run(*argv):
    return subprocess.run(argv, check=True, stdout=subprocess.PIPE,
                          text=True, timeout=40).stdout


def pod_index(pods):
    by_ip = {}
    for p in pods:
        spec, status = p["spec"], p["status"]
        if spec.get("hostNetwork") or status.get("phase") != "Running":
            continue
        for ip in status.get("podIPs", []):
            by_ip[ip["ip"]] = (spec["nodeName"], p["metadata"]["name"], p["metadata"]["uid"])
    return by_ip


def extract(lines, node, pods, outside):
    """Use original source and reply source to resolve Service DNAT to a pod."""
    for line in lines:
        fields = line.split()
        if len(fields) < 6 or fields[2] not in ("tcp", "udp", "sctp"):
            continue
        if "[UNREPLIED]" in fields or "[ASSURED]" not in fields:
            continue
        if fields[2] != "udp" and fields[5] not in ("ESTABLISHED", "TIME_WAIT", "CLOSE_WAIT", "FIN_WAIT", "LAST_ACK"):
            continue
        endpoints = re.findall(r'\bsrc=(\S+) dst=\S+ sport=(\d+) dport=\d+', line)
        if len(endpoints) != 2:
            continue
        src, dst = (pods.get(ip) for ip, _ in endpoints)
        state = "UDP" if fields[2] == "udp" else fields[5]
        if not src or not dst:
            local = src or dst
            if local and local[0] == node:
                outside[(local[1], local[2], "out" if src else "in", fields[2].upper(),
                         int(endpoints[1][1]), state)] += 1
            continue
        if src[0] != node or src == dst:
            continue
        yield dict(src=src[1], dst=dst[1], srcUID=src[2], dstUID=dst[2],
                   port=int(endpoints[1][1]), protocol=fields[2].upper())


def sample(context, namespace):
    data = run("kubectl", "--context", context, "--request-timeout=30s", "get",
               "--raw=/api/v1/namespaces/" + namespace + "/pods")
    pods = pod_index(json.loads(data)["items"])
    records = []
    outside = Counter()
    for node in sorted({p[0] for p in pods.values()}):
        if not re.fullmatch(r"[a-z0-9][a-z0-9.-]*", node):
            raise ValueError("Invalid node")
        owner = run("docker", "inspect", "--type", "container", "--format",
                    '{{index .Config.Labels "io.x-k8s.kind.cluster"}}', node).strip()
        if not owner or "kind-" + owner != context:
            raise ValueError("Node does not belong to selected local kind cluster")
        dump = run("docker", "exec", node, "conntrack", "-L", "-o", "extended")
        records.extend(extract(dump.splitlines(), node, pods, outside))
        if len(records) > 50000:
            raise ValueError("Too many records")
    stamp = datetime.datetime.now(datetime.timezone.utc).isoformat()
    return dict(kind="KuSegConntrack", context=context, namespace=namespace,
                time=stamp, connections=records,
                outside=[dict(pod=p, uid=uid, direction=d, protocol=proto, port=port,
                              state=state, count=n)
                         for (p, uid, d, proto, port, state), n in sorted(outside.items())])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--context", required=True)
    parser.add_argument("--namespace", required=True)
    parser.add_argument("--interval", type=int, default=0, help="seconds, default one sample")
    parser.add_argument("--directory", type=Path, default=Path.home()/".config/kuseg/traffic")
    args = parser.parse_args()
    if not re.fullmatch(r"kind-[a-z0-9][a-z0-9.-]*", args.context) or not re.fullmatch(
            r"[a-z0-9]([-a-z0-9]*[a-z0-9])?", args.namespace):
        parser.error("Expected a kind context and one namespace")
    if args.interval and args.interval < 10:
        parser.error("Use an interval of at least 10 seconds")
    args.directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    while True:
        try:
            result = sample(args.context, args.namespace)
            with tempfile.NamedTemporaryFile(mode="w", dir=args.directory, delete=False) as out:
                json.dump(result, out, separators=(",", ":"))
            os.replace(out.name, args.directory/(args.namespace + ".json"))
            print(result["time"], "connections", len(result["connections"]), flush=True)
        except (ValueError, KeyError, OSError, subprocess.SubprocessError) as err:
            print("Sample failed:", err, file=sys.stderr)
            if not args.interval:
                return 1
        if not args.interval:
            return 0
        time.sleep(args.interval)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except KeyboardInterrupt:
        pass
