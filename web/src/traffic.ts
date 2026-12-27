import { key, type Link } from "./model.ts";

export type Counter = { pod: string; rx: number; tx: number; at: string };
export type Flow = {
  samples?: number;
  edge: Link;
  forwarded: number;
  dropped: number;
  tracked: number;
  first: string;
  last: string;
};
export type TrafficReport = {
  history?: Sample[];
  source: "conntrack" | "hubble" | "none";
  first?: string;
  last?: string;
  counters?: Counter[];
  warnings?: string[];
  flows: Flow[];
  replies: number;
  skipped: number;
  unmatched: number;
  outside?: {
    pod: string;
    direction: string;
    protocol: string;
    port: number;
    state: string;
    count: number;
  }[];
};
export function rate(
  previous: Counter | undefined,
  current: Counter,
  field: "rx" | "tx",
) {
  if (!previous || previous.pod !== current.pod) return;
  const elapsed = Date.parse(current.at) - Date.parse(previous.at);
  if (elapsed <= 0 || current[field] < previous[field]) return;
  return (current[field] - previous[field]) * 1000 / elapsed;
}

export function evidence(report?: TrafficReport) {
  return new Map(
    report?.flows.filter((f) => f.forwarded + f.tracked > 0).map(
      (f) => [key(f.edge), f],
    ),
  );
}
export function observedLinks(edges: Link[], report?: TrafficReport) {
  const known = new Set(edges.map(key));
  return [...evidence(report)].filter(([k]) => !known.has(k)).map(([, f]) =>
    f.edge
  );
}

// Keep distinct conntrack observations in this tab only. A persistent TCP
// connection may appear many times, so never sum records across snapshots.
type Sample = Pick<TrafficReport, "last" | "flows">;
const observationWindow = 15 * 60 * 1000;
const maxObservations = 30;

export function mergeTraffic(
  previous: TrafficReport | undefined,
  next: TrafficReport,
): TrafficReport {
  if (next.source !== "conntrack" || !next.last) return next;
  const latest = Date.parse(next.last);
  if (!Number.isFinite(latest)) return next;
  const samples: Sample[] = [{
    last: next.last,
    flows: next.flows,
  }];
  const merged = new Map<string, Flow>();
  let records = 0;
  function include(sample: Sample) {
    for (const flow of sample.flows) {
      const id = key(flow.edge);
      const item = merged.get(id);
      if (item) {
        item.first = flow.first;
        item.tracked = Math.max(item.tracked, flow.tracked);
        item.samples = (item.samples ?? 1) + 1;
      } else merged.set(id, { ...flow, samples: 1 });
    }
    records += sample.flows.length;
  }
  include(samples[0]);
  if (previous?.source === "conntrack") {
    for (const sample of previous.history ?? []) {
      const age = latest - Date.parse(sample.last ?? "");
      if (!Number.isFinite(age) || age <= 0) continue;
      if (
        age > observationWindow || samples.length >= maxObservations ||
        records + sample.flows.length > 30000
      ) break;
      // Drop whole older samples instead of retaining arbitrary subsets.
      const additions = sample.flows.filter((f) =>
        !merged.has(key(f.edge))
      ).length;
      if (merged.size + additions > 5000) break;
      samples.push(sample);
      include(sample);
    }
  }
  return {
    ...next,
    first: samples.at(-1)?.last,
    flows: [...merged.values()],
    history: samples,
  };
}

export function stale(report: TrafficReport, now: number) {
  if (report.source !== "conntrack") return false;
  const age = now - Date.parse(report.last ?? "");
  return !Number.isFinite(age) || Math.abs(age) > 60000;
}
