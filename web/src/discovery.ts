import type { Graph } from "./model.ts";
import { evidence, type TrafficReport } from "./traffic.ts";

type Binding = {
  name: string;
  protocol: string;
  port: number;
  target?: number;
};

export type Profile = {
  status: "likely" | "supported" | "conflict" | "unknown";
  role?: string;
  evidence?: string[];
  services?: Binding[];
  truncated?: boolean;
};

export type Recognition = {
  title: string;
  profile?: Profile;
  activity?: string;
};

// Traffic describes observed behaviour only. Never promote it to a policy edge.
export function recognize(
  graph: Graph,
  profiles?: Record<string, Profile>,
  traffic?: TrafficReport,
) {
  const sources = new Set<string>(), destinations = new Set<string>();
  for (const { edge } of evidence(traffic).values()) {
    sources.add(edge.from);
    destinations.add(edge.to);
  }
  const results = new Map<string, Recognition>();
  for (const { id } of graph.nodes) {
    const profile = profiles?.[id];
    const client = sources.has(id), server = destinations.has(id);
    const activity = client && server ? "Клиент и сервер"
      : client ? "Клиент" : server ? "Сервер" : undefined;
    let title = activity || (profile?.services?.length ? "Есть Service" : "Роль неизвестна");
    if (profile?.status === "conflict") title = "Спорная роль";
    else if (profile?.role) {
      title = profile.role + (profile.status === "likely" ? " ?" : "");
    }
    results.set(id, { title, profile, activity });
  }
  return results;
}
