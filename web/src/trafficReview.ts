import { key, type Link } from "./model.ts";
import { type Report, status } from "./reach.ts";
import type { Flow, TrafficReport } from "./traffic.ts";

type Category = "conflict" | "drops" | "partial" | "missing" | "unknown";
export type TrafficFinding = {
  category: Category;
  flow: Flow;
  verdict: string;
  inGraph: boolean;
};
export type TrafficReview = {
  findings: TrafficFinding[];
  unobserved: Link[];
  outside: number;
};

export function reviewTraffic(
  edges: Link[],
  traffic: TrafficReport,
  report?: Report,
): TrafficReview {
  const findings: TrafficFinding[] = [];
  const known = new Set(edges.map(key));
  const observed = new Set<string>();
  const decisions = new Map(
    report?.rows.map((r) => [key(r.edge), status(r.before)]),
  );
  const priority: Category[] = [
    "conflict",
    "drops",
    "partial",
    "missing",
    "unknown",
  ];
  for (const flow of traffic.flows) {
    const k = key(flow.edge);
    const inGraph = known.has(k);
    const passed = flow.forwarded > 0 || flow.tracked > 0;
    if (passed) observed.add(k);
    const verdict = decisions.get(k) ?? "Неизвестно";
    let category: Category;
    if (passed && verdict === "Запрещено") category = "conflict";
    else if (flow.dropped > 0) category = "drops";
    else if (!passed) continue;
    else if (verdict === "Частично") category = "partial";
    else if (verdict === "Неизвестно") category = "unknown";
    else if (!inGraph) category = "missing";
    else continue;
    findings.push({ category, flow, verdict, inGraph });
  }
  findings.sort((x, y) =>
    priority.indexOf(x.category) - priority.indexOf(y.category)
  );
  return {
    findings,
    unobserved: edges.filter((e) => !observed.has(key(e))),
    outside: (traffic.outside ?? []).reduce((n, o) => n + o.count, 0),
  };
}

export function atRisk(report: Report, observations: Map<string, Flow>) {
  return report.rows.filter((r) => observations.has(key(r.edge)) && r.lost > 0);
}

export function filterLinks(edges: Link[], query: string): Link[] {
  const terms = query.trim().toLowerCase().split(/\s+/);
  if (!terms[0]) return edges;
  return edges.filter(({ from, to, port, protocol }) => {
    const line = `${from} → ${to} · ${port}/${protocol}`.toLowerCase();
    return terms.every((term) => line.includes(term));
  });
}
