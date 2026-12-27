export type Resource = {
  id: string;
  name: string;
  namespace: string;
  kind: string;
  labels: Record<string, string> | null;
};
export type Link = {
  from: string;
  to: string;
  protocol: string;
  port: number;
  origin: string;
};
export type Graph = { nodes: Resource[]; edges: Link[] };
export type Project = Graph & {
  warnings: string[];
  profiles?: Record<string, import("./discovery.ts").Profile>;
};
export type Analysis = {
  segments: Record<string, number>;
  path: string[] | null;
};

export const key = (e: Link) => [e.from, e.to, e.protocol, e.port].join("|");
export const title = (n: Resource) => n.namespace + "/" + n.name;

export async function post<T>(
  path: string,
  body: unknown,
  signal?: AbortSignal,
  token?: string,
): Promise<T> {
  const response = await fetch("/api/" + path, {
    signal,
    method: "POST",
    redirect: "error",
    headers: {
      "Content-Type": "application/json",
      ...(token ? { Authorization: "Bearer " + token } : {}),
    },
    body: JSON.stringify(body),
  });
  const data = await response.json();
  if (!response.ok) throw new Error(data.error || "Ошибка API");
  return data;
}

// Layer acyclic components by depth. Break cycles in stable order for display only.
export function layout(g: Graph) {
  const incoming = new Map(g.nodes.map((n) => [n.id, 0]));
  const parents = new Map(g.nodes.map((n) => [n.id, [] as string[]]));
  const next = new Map(g.nodes.map((n) => [n.id, [] as string[]]));
  for (const e of g.edges) {
    incoming.set(e.to, incoming.get(e.to)! + 1);
    parents.get(e.to)!.push(e.from);
    next.get(e.from)!.push(e.to);
  }
  const pos: Record<string, { x: number; y: number }> = {};
  // Leave room for port, verdict and traffic count between adjacent nodes.
  const column = 460, rowHeight = 152;
  let x = 0;
  while (incoming.size) {
    const layer = [...incoming.keys()].filter((id) => !incoming.get(id));
    if (!layer.length) layer.push([...incoming.keys()][0]);
    const center = (id: string) => {
      const prev = parents.get(id)!;
      return prev.reduce((sum, p) => sum + (pos[p]?.y ?? 0), 0) /
        Math.max(prev.length, 1);
    };
    layer.sort((a, b) => center(a) - center(b));
    // Split wide layers into columns so disconnected imports stay navigable.
    const rows = Math.max(4, Math.ceil(Math.sqrt(layer.length * 2)));
    layer.forEach((id, i) => {
      pos[id] = {
        x: x + Math.floor(i / rows) * column,
        y: (i % rows - (Math.min(rows, layer.length) - 1) / 2) * rowHeight,
      };
      incoming.delete(id);
      for (const to of next.get(id)!) {
        if (incoming.has(to)) incoming.set(to, incoming.get(to)! - 1);
      }
    });
    x += Math.ceil(layer.length / rows) * column;
  }
  return pos;
}

export function changeEdges(edges: Link[], original: string, draft?: Link) {
  if (!draft) return edges.filter((e) => key(e) !== original);
  if (
    !draft.from || !draft.to || !Number.isInteger(draft.port) ||
    draft.port < 1 || draft.port > 65535
  ) {
    throw new Error("Выберите узлы и целый порт от 1 до 65535.");
  }
  if (edges.some((e) => key(e) !== original && key(e) === key(draft))) {
    throw new Error("Такая связь уже есть.");
  }
  if (original) return edges.map((e) => key(e) === original ? draft : e);
  return [...edges, draft];
}

export function changes(initial: Link[], current: Link[]) {
  const oldKeys = new Set(initial.map(key)),
    newKeys = new Set(current.map(key));
  return {
    added: current.filter((e) => !oldKeys.has(key(e))),
    removed: initial.filter((e) => !newKeys.has(key(e))),
  };
}
