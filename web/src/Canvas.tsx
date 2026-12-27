import { RoleIcon } from "./RoleIcon.tsx";
import { roleIcon, type IconKind } from "./roles.ts";
import type { Recognition } from "./discovery.ts";
import type { Flow } from "./traffic.ts";
import { useMemo } from "react";
import {
  BaseEdge,
  ConnectionLineType,
  type Edge,
  type EdgeProps,
  Handle,
  MarkerType,
  type Node,
  type NodeProps,
  Panel,
  Position,
  ReactFlow,
  useNodesState,
  useReactFlow,
} from "@xyflow/react";
import {
  type Analysis,
  type Graph,
  key,
  layout,
  type Resource,
} from "./model.ts";

type Tile = Node<{
  resource: Resource;
  role?: string;
  icon?: IconKind;
  group?: number;
  focus?: boolean;
}, "tile">;

function Workload({ data }: NodeProps<Tile>) {
  const { resource: n, role, group, focus } = data;
  const icon = data.icon ?? "workload";
  return (
    <div className={"tile" + (focus ? " focus" : "")} data-role={icon}>
      <Handle type="target" position={Position.Left} />
      <div className="tileMain">
        <div className="tileIcon"><RoleIcon kind={icon} /></div>
        <div className="tileText">
          <strong title={n.name}>{n.name}</strong>
          <div className="tileRole" title={role}>{role}</div>
        </div>
      </div>
      <div className="tileSub">
        <span title={n.namespace}>{n.namespace}</span>
        {group ? "S" + group : n.kind}
      </div>
      <Handle type="source" position={Position.Right} />
    </div>
  );
}

const fitOptions = { padding: 0.14, maxZoom: 1.15 };
function Zoom() {
  const { zoomIn, zoomOut, fitView } = useReactFlow();
  return (
    <Panel position="bottom-left" className="zoom">
      <button type="button" aria-label="Уменьшить" onClick={() => zoomOut()}>
        −
      </button>
      <button type="button" aria-label="Увеличить" onClick={() => zoomIn()}>
        +
      </button>
      <button type="button" onClick={() => fitView(fitOptions)}>
        Весь граф
      </button>
    </Panel>
  );
}
const nodeTypes = { tile: Workload };

// Keep incoming arrows separate. Return edges and self-loops go around the nodes.
function Route(edge: EdgeProps) {
  const { sourceX: x, sourceY: y, targetX: tx, targetY: ty } = edge;
  const forward = tx > x + 36;
  const middle = (y + ty) / 2;
  const labelY = forward || Math.abs(y - ty) > 100
    ? middle
    : Math.min(y, ty) - 62;
  const path = forward
    ? `M ${x} ${y} L ${tx} ${ty}`
    : `M ${x} ${y} H ${x + 18} V ${labelY} H ${tx - 18} V ${ty} H ${tx}`;
  return (
    <BaseEdge
      id={edge.id}
      style={edge.style}
      label={edge.label}
      labelStyle={edge.labelStyle}
      labelBgStyle={edge.labelBgStyle}
      labelBgPadding={edge.labelBgPadding}
      labelBgBorderRadius={0}
      markerEnd={edge.markerEnd}
      interactionWidth={edge.interactionWidth}
      path={path}
      labelX={(x + tx) / 2}
      labelY={labelY}
    />
  );
}
const edgeTypes = { route: Route };
type Props = {
  graph: Graph;
  recognition: Map<string, Recognition>;
  observations: Map<string, Flow>;
  extra: Graph["edges"];
  inspectTraffic: () => void;
  verdicts: Map<string, string>;
  selection: string;
  analysis?: Analysis;
  pick: (id: string) => void;
  connect: (from: string, to: string) => void;
};

export function Canvas(
  {
    graph,
    recognition,
    verdicts,
    selection,
    analysis,
    pick,
    connect,
    observations,
    extra,
    inspectTraffic,
  }: Props,
) {
  // Remounted on import only. Editing edges preserves dragged positions.
  const initial = useMemo(() => {
    const coords = layout(graph);
    return graph.nodes.map<Tile>((n) => ({
      id: n.id,
      type: "tile",
      position: coords[n.id],
      data: { resource: n },
    }));
  }, [graph.nodes]);
  const [nodes, , onNodesChange] = useNodesState<Tile>(initial);
  const path = analysis?.path || [];
  const visible = nodes.map((n) => {
    const info = recognition.get(n.id)!;
    return {
      ...n,
      data: {
        ...n.data,
        role: info.title,
        icon: roleIcon(info),
        group: analysis?.segments[n.id],
        focus: selection === n.id || path.includes(n.id),
      },
    };
  });
  const pairs = new Map<string, typeof graph.edges>();
  const existing = new Set(graph.nodes.map((n) => n.id));
  const overlay = new Set(extra.map(key));
  for (const e of [...graph.edges, ...extra]) {
    if (!existing.has(e.from) || !existing.has(e.to)) continue;
    const pair = e.from + "|" + e.to;
    if (!pairs.has(pair)) pairs.set(pair, []);
    pairs.get(pair)!.push(e);
  }
  const edges: Edge[] = [...pairs.values()].map((links) => {
    const { from, to } = links[0];
    const onPath = path.some((v, i) => v === from && path[i + 1] === to);
    const active = links.some((e) => key(e) === selection) || onPath;
    const color = active ? "#000" : "#555";
    const selected = links.find((e) => key(e) === selection) ||
      links[0];
    const verdict = verdicts.get(key(selected));
    const seen = observations.get(key(selected));
    const sample = seen
      ? " · " +
        (seen.tracked ? "CT макс. " + seen.tracked : "Hubble " + seen.forwarded)
      : "";
    return {
      id: key(selected),
      type: "route",
      source: from,
      target: to,
      label: selected.port + "/" + selected.protocol +
        (verdict ? " · " + verdict : "") + sample +
        (links.length > 1 ? " +" + (links.length - 1) : ""),
      style: {
        strokeDasharray: overlay.has(key(selected))
          ? "2 4"
          : verdict && verdict !== "Разрешено"
          ? "5 4"
          : undefined,
        stroke: color,
        strokeWidth: active ? 2.5 : 1.2,
      },
      labelStyle: {
        fontSize: 11,
        fontFamily: "monospace",
        fontWeight: active ? 700 : 400,
        fill: "#111",
      },
      labelBgStyle: { fill: "#fff" },
      labelBgPadding: [5, 4],
      markerEnd: { type: MarkerType.ArrowClosed, color, width: 17, height: 17 },
      interactionWidth: 22,
    };
  });
  return (
    <ReactFlow<Tile, Edge>
      nodes={visible}
      edges={edges}
      nodeTypes={nodeTypes}
      edgeTypes={edgeTypes}
      onNodesChange={onNodesChange}
      onNodeClick={(_, n) => pick(n.id)}
      onEdgeClick={(_, e) => overlay.has(e.id) ? inspectTraffic() : pick(e.id)}
      onPaneClick={() => pick("")}
      onConnect={({ source, target }) => connect(source, target)}
      deleteKeyCode={null}
      fitView
      fitViewOptions={fitOptions}
      connectionLineType={ConnectionLineType.Straight}
      minZoom={0.05}
      maxZoom={2}
    >
      <Zoom />
    </ReactFlow>
  );
}
