import { key, type Link } from "./model.ts";
import type { Policy } from "./Change.tsx";

export type Proposed = {
  metadata: { name: string; namespace: string };
  spec: Policy["spec"] | null;
};
export type Inventory = {
  snapshot?: string;
  pods?: unknown[];
  policies: Proposed[];
};
export type Model = Inventory & { edges: Link[] };
export type Counts = { allowed: number; denied: number; unknown: number };
export type Delta = {
  before: Counts;
  after: Counts;
  lost: number;
  opened: number;
};
export type Example = {
  from: string;
  to: string;
  protocol: string;
  port: number;
  before: string;
  after: string;
};
export type Row = Delta & { edge: Link; example?: Example };
export type Report = {
  rows: Row[];
  dependencies: Delta;
  other: Delta;
  missing: number;
  examples: Example[];
  truncated: boolean;
};

export function minimalPolicy({ metadata, spec }: Proposed): Proposed {
  return {
    metadata: {
      name: metadata.name,
      namespace: metadata.namespace || "default",
    },
    spec,
  };
}

export function status(c: Counts) {
  if (c.allowed && c.denied) return "Частично";
  if (c.unknown || !c.allowed && !c.denied) return "Неизвестно";
  return c.allowed ? "Разрешено" : "Запрещено";
}
export function allowedEdges(edges: Link[], report: Report) {
  const allowed = new Set(
    report.rows.filter((r) => status(r.after) === "Разрешено").map((r) =>
      key(r.edge)
    ),
  );
  return edges.filter((e) => allowed.has(key(e)));
}

// Preserve removed dependencies as test cases for a proposed policy change.
export function scenarios(model: Model, baseline: Link[]): Model {
  const current = new Set(model.edges.map(key));
  return {
    ...model,
    edges: [...model.edges, ...baseline.filter((e) => !current.has(key(e)))],
  };
}
