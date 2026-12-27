import { RoleIcon } from "./RoleIcon.tsx";
import { roleIcon } from "./roles.ts";
import type { Recognition } from "./discovery.ts";
import { ServiceDetails } from "./ServiceDetails.tsx";
import { useState } from "react";
import {
  type Analysis,
  type Graph,
  key,
  type Link,
  type Resource,
  title,
} from "./model.ts";

type Props = {
  recognition: Map<string, Recognition>;
  graph: Graph;
  selection: string;
  draft?: Link;
  analysis?: Analysis;
  analyzing: boolean;
  pick: (id: string) => void;
  connect: (from: string, to: string) => void;
  save: (link?: Link) => void;
  canFilter: boolean;
  analyze: (from: string, to: string, filtered: boolean) => void;
};
function Select(
  { nodes, value, onChange, label }: {
    nodes: Resource[];
    value: string;
    onChange: (id: string) => void;
    label: string;
  },
) {
  return (
    <label>
      {label}
      <select value={value} onChange={(e) => onChange(e.target.value)}>
        {nodes.map((n) => (
          <option key={n.id} value={n.id}>{title(n)} · {n.kind}</option>
        ))}
      </select>
    </label>
  );
}
function Editor(
  { initial, graph, save, editing }: {
    initial: Link;
    graph: Graph;
    save: Props["save"];
    editing: boolean;
  },
) {
  const [edge, set] = useState(initial);
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        save({ ...edge, origin: "manual" });
      }}
    >
      <Select
        nodes={graph.nodes}
        label="Источник"
        value={edge.from}
        onChange={(from) => set({ ...edge, from })}
      />
      <button
        type="button"
        className="subtle"
        onClick={() => set({ ...edge, from: edge.to, to: edge.from })}
      >
        Сменить направление
      </button>
      <Select
        nodes={graph.nodes}
        label="Получатель"
        value={edge.to}
        onChange={(to) => set({ ...edge, to })}
      />
      <div className="fields">
        <label>
          Порт пода<input
            type="number"
            min={1}
            max={65535}
            required
            value={edge.port || ""}
            onChange={(e) => set({ ...edge, port: Number(e.target.value) })}
          />
        </label>
        <label>
          Протокол<select
            value={edge.protocol}
            onChange={(e) => set({ ...edge, protocol: e.target.value })}
          >
            {["TCP", "UDP", "SCTP"].map((p) => <option key={p}>{p}</option>)}
          </select>
        </label>
      </div>
      <p>
        {edge.from === edge.to ? "Правило для подов одной группы. " : ""}Для
        связи будут созданы исходящее и входящее правила.
      </p>
      <button type="submit" className="full">
        {editing ? "Сохранить" : "Добавить связь"}
      </button>
      {editing && (
        <button
          type="button"
          className="danger full"
          onClick={() => save()}
        >
          Удалить связь
        </button>
      )}
    </form>
  );
}

function AnalysisForm({ graph, analysis, analyze, canFilter }: Props) {
  const [source, from] = useState(graph.nodes[0].id);
  const [target, to] = useState(graph.nodes.at(-1)!.id);
  const [show, display] = useState(false);
  const path = analysis?.path;
  const [filtered, filter] = useState(false);
  return (
    <>
      <p>
        Группы Louvain отмечены на графе. Разрешения остаются без изменений.
      </p>
      {analysis &&
        [...new Set(Object.values(analysis.segments))].sort((a, b) => a - b)
          .map((i) => (
            <p key={i}>
              <b>S{i}</b> ·{" "}
              {graph.nodes.filter((n) => analysis.segments[n.id] === i).map(
                (n) => n.name,
              ).join(", ")}
            </p>
          ))}
      <hr />
      <h3>Цепочка зависимостей</h3>
      <Select
        nodes={graph.nodes}
        label="Источник"
        value={source}
        onChange={(s) => {
          from(s);
          display(false);
        }}
      />
      <Select
        nodes={graph.nodes}
        label="Получатель"
        value={target}
        onChange={(s) => {
          to(s);
          display(false);
        }}
      />
      <label className="row filterPath">
        <input
          type="checkbox"
          disabled={!canFilter}
          checked={filtered}
          onChange={(e) => {
            filter(e.target.checked);
            display(false);
          }}
        />Только разрешённые для всех пар подов связи
      </label>
      <button
        type="button"
        className="full"
        onClick={() => {
          display(true);
          analyze(source, target, filtered);
        }}
      >
        Найти путь BFS
      </button>
      {show && path && (
        <p className="path">
          {path.length
            ? path.map((id) => graph.nodes.find((n) => n.id === id)!.name).join(
              " → ",
            )
            : "Пути нет"}
        </p>
      )}
      <p>Путь по стрелкам не гарантирует прямого сетевого доступа.</p>
    </>
  );
}

export function Inspector(props: Props) {
  const { graph, selection, draft, analyzing, pick, connect, save } = props;
  const n = graph.nodes.find((n) => n.id === selection);
  const edge = graph.edges.find((e) => key(e) === selection);
  const edit = draft || edge;
  const links = graph.edges.filter((e) =>
    !n || e.from === n.id || e.to === n.id
  );
  const nodes = new Map(graph.nodes.map((node) => [node.id, node]));
  return (
    <aside>
      <div className="row spread">
        <h2>
          {analyzing
            ? "Сегментация"
            : n
            ? (
              <span className="inspectorTitle">
                <RoleIcon kind={roleIcon(props.recognition.get(n.id)!)} />
                {n.name}
              </span>
            )
            : edit
            ? edge ? "Изменить связь" : "Новая связь"
            : "Связи"}
        </h2>
        {n || edit || analyzing
          ? (
            <button
              type="button"
              aria-label="Закрыть"
              onClick={() => pick("")}
            >
              Закрыть
            </button>
          )
          : (
            <button
              type="button"
              aria-label="Добавить связь"
              onClick={() => connect("", "")}
            >
              Добавить связь
            </button>
          )}
      </div>
      {analyzing ? <AnalysisForm {...props} /> : edit
        ? (
          <Editor
            key={JSON.stringify(edit)}
            initial={edit}
            graph={graph}
            save={save}
            editing={!!edge}
          />
        )
        : (
          <>
            {n
              ? (
                <>
                  <p>{n.kind} · {n.namespace}</p>
                  <ServiceDetails info={props.recognition.get(n.id)!} />
                  <div className="tags">
                    {Object.entries(n.labels || {}).map(([k, v]) => (
                      <code key={k}>{k}={v}</code>
                    ))}
                  </div>
                  <button
                    type="button"
                    className="full"
                    onClick={() => connect(n.id, "")}
                  >
                    Добавить связь
                  </button>
                  <hr />
                </>
              )
              : (
                <p>
                  Соедините правый выход одного узла с левым входом другого.
                </p>
              )}
            {!links.length ? <p>Связей пока нет.</p> : (
              <table>
                <thead>
                  <tr>
                    <th>Источник → получатель</th>
                    <th>Порт</th>
                    <th>Данные</th>
                  </tr>
                </thead>
                <tbody>
                  {links.map((e) => {
                    const from = nodes.get(e.from)!;
                    const to = nodes.get(e.to)!;
                    const label = title(from) + " → " + title(to) + " · " +
                      e.port + "/" + e.protocol;
                    return (
                      <tr key={key(e)} onClick={() => pick(key(e))}>
                        <td>
                          <button
                            type="button"
                            title={label}
                            aria-label={label}
                          >
                            {from.name} → {to.name}
                          </button>
                        </td>
                        <td>{e.port}/{e.protocol}</td>
                        <td>
                          {e.origin === "config"
                            ? "YAML"
                            : e.origin === "cluster"
                            ? "K8s"
                            : e.origin === "traffic"
                            ? "Трафик"
                            : "Вручную"}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            )}
          </>
        )}
    </aside>
  );
}
