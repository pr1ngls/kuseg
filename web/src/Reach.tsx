import type { Flow } from "./traffic.ts";
import { atRisk } from "./trafficReview.ts";
import {
  createContext,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { key, type Link, post, type Resource } from "./model.ts";
import {
  type Counts,
  type Example,
  minimalPolicy,
  type Model,
  type Proposed,
  type Report,
  type Row,
  status,
} from "./reach.ts";

export const Observations = createContext(new Map<string, Flow>());

type Result = { data?: Report; error?: string };

export function useReach(
  model?: Model,
  changes?: Proposed[],
  probe?: Link,
): Result {
  const request = useMemo(
    () =>
      model &&
      {
        ...model,
        policies: model.policies.map(minimalPolicy),
        changes: changes?.map(minimalPolicy),
        probe,
      },
    [model, changes, probe],
  );
  const [result, set] = useState<Result & { request?: typeof request }>({});
  useEffect(() => {
    if (!request) return;
    const controller = new AbortController();
    const { signal } = controller;
    post<Report>("reachability", request, signal).then((data) => {
      if (!signal.aborted) set({ request, data });
    }).catch((e) => {
      if (!signal.aborted) set({ request, error: e.message });
    });
    return () => controller.abort();
  }, [request]);
  return result.request === request ? result : {};
}
function pair(c: Counts) {
  const total = c.allowed + c.denied + c.unknown;
  return total
    ? status(c) + " · " + c.allowed + "/" + total +
      (c.unknown ? " · ? " + c.unknown : "")
    : "Нет подов";
}
function Evidence({ sample, compare }: { sample: Example; compare: boolean }) {
  return (
    <div className="evidence">
      <b>{sample.from} → {sample.to} · {sample.port}/{sample.protocol}</b>
      <div>{compare ? "До · " : ""}{sample.before}</div>
      {compare && <div>После · {sample.after}</div>}
    </div>
  );
}
function Connection({ row, compare }: { row: Row; compare: boolean }) {
  const { edge, example } = row;
  const flow = useContext(Observations).get(key(edge));
  return (
    <details className="connection">
      <summary>
        <code>{edge.from} → {edge.to} · {edge.port}/{edge.protocol}</code>
        <span>{pair(row.before)}{compare && " → " + pair(row.after)}</span>
        {flow && (
          <b>Наблюдалась · {new Date(flow.last).toLocaleString("ru-RU")}</b>
        )}
        {row.lost > 0 && <b>Закроются {row.lost}</b>}
        {row.opened > 0 && <b>Откроются {row.opened}</b>}
      </summary>
      {example
        ? <Evidence sample={example} compare={compare} />
        : <p>В снимке нет подходящих подов хотя бы для одного узла.</p>}
    </details>
  );
}

export function Impact(
  { result, compare = true }: { result: Result; compare?: boolean },
) {
  const [limit, more] = useState(40);
  const [search, filter] = useState("");
  const { data, error } = result;
  const observed = useContext(Observations);
  if (error) {
    return <p role="alert" className="notice">Расчёт недоступен. {error}</p>;
  }
  if (!data) return <p role="status">Расчёт доступа…</p>;
  const { dependencies: d, other: o } = data;
  const risks = compare ? atRisk(data, observed) : [];
  const rank = (r: Row) =>
    r.lost && observed.has(key(r.edge))
      ? -1
      : r.lost
      ? 0
      : r.opened
      ? 1
      : status(r.after) !== "Разрешено"
      ? 2
      : 3;
  const rows = data.rows.filter((r) =>
    key(r.edge).toLowerCase().includes(search.toLowerCase())
  ).sort((a, b) => rank(a) - rank(b));
  return (
    <div className="impact">
      <h3>{compare ? "Изменения доступа" : "Доступ по NetworkPolicy"}</h3>
      <p>
        Одна проверка — пара подов, порт получателя и протокол. Для YAML
        используется один под на шаблон. Вне графа проверены порты контейнеров и
        связей.
      </p>
      {data.truncated && (
        <p className="warning">
          Неполный расчёт вне графа. Достигнут лимит в 500 000 проверок.
        </p>
      )}
      {data.missing > 0 && (
        <p className="warning">
          Связи без подов с одной или обеих сторон не попали в итоги ({data
            .missing}).
        </p>
      )}
      {risks.length > 0 && (
        <div role="alert" className="warning">
          <b>Под риском наблюдаемые связи ({risks.length})</b>
          <div>
            Для части пар подов модель предсказывает потерю доступа. Проверьте
            реплики и время наблюдения.
          </div>
          {risks.slice(0, 5).map(({ edge: e }) => (
            <div key={key(e)}>{e.from} → {e.to} · {e.port}/{e.protocol}</div>
          ))}
        </div>
      )}
      {d.lost > 0 && (
        <p className="warning">
          <b>
            Могут перестать работать {d.lost} соединений из проверяемого набора.
          </b>{" "}
          Проверьте изменения ниже.
        </p>
      )}
      <div className="tableWrap">
        <table>
          <thead>
            <tr>
              <th>Область</th>
              <th>Разрешено</th>
              <th>Запрещено</th>
              <th>Неизвестно</th>
              {compare && (
                <>
                  <th>Закроются</th>
                  <th>Откроются</th>
                </>
              )}
            </tr>
          </thead>
          <tbody>
            {[d, o].map((delta, i) => (
              <tr key={i}>
                <td>{i ? "Вне графа" : "По связям"}</td>
                {(["allowed", "denied", "unknown"] as const).map((k) => (
                  <td key={k}>
                    {delta.before[k]}
                    {compare && " → " + delta.after[k]}
                  </td>
                ))}
                {compare && (
                  <>
                    <td>{delta.lost}</td>
                    <td>{delta.opened}</td>
                  </>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {compare && (
        <p>
          Слева текущее состояние, справа результат моделирования. Переходы с
          неизвестным результатом не считаются открытием или закрытием.
        </p>
      )}
      {data.examples.length > 0 && (
        <details>
          <summary>Соединения вне графа ({data.examples.length})</summary>
          <p>
            Отсутствие связи в конфигурациях не доказывает, что доступ лишний.
          </p>
          {data.examples.map((sample, i) => (
            <Evidence key={i} sample={sample} compare={compare} />
          ))}
        </details>
      )}
      {!!data.rows.length && (
        <>
          <p>
            Связи графа · разрешённые пары / все пары. Раскройте строку для
            примера решения.
          </p>
          {data.rows.length > 8 && (
            <input
              type="search"
              aria-label="Поиск связи"
              placeholder="Узел, порт или протокол"
              value={search}
              onChange={(e) => {
                filter(e.target.value);
                more(40);
              }}
            />
          )}
          {rows.slice(0, limit).map((r) => (
            <Connection key={key(r.edge)} row={r} compare={compare} />
          ))}
          {rows.length > limit && (
            <button
              type="button"
              onClick={() => more(limit + 40)}
            >
              Ещё связи
            </button>
          )}
        </>
      )}
      <small>
        Модель не проверяет живой трафик, DNS, правила конкретного CNI и наличие
        слушателя. Для ipBlock и неизвестных меток namespace возможен ответ
        «Неизвестно».
      </small>
    </div>
  );
}

export function Comparison(
  { model, changes }: { model: Model; changes: Proposed[] },
) {
  const result = useReach(model, changes);
  return <Impact result={result} />;
}

function Probe(
  { model, nodes, changes }: {
    model: Model;
    nodes: string[];
    changes?: Proposed[];
  },
) {
  const [edge, set] = useState<Link>(
    model.edges[0] ||
      {
        from: nodes[0],
        to: nodes.at(-1)!,
        port: 80,
        protocol: "TCP",
        origin: "manual",
      },
  );
  const [probe, check] = useState<Link>();
  const result = useReach(probe ? model : undefined, changes, probe);
  function update(patch: Partial<Link>) {
    set({ ...edge, ...patch });
    check(undefined);
  }
  const row = result.data?.rows[0];
  return (
    <form
      className="probe"
      onSubmit={(e) => {
        e.preventDefault();
        check({ ...edge });
      }}
    >
      <h3>Проверить прямое соединение</h3>
      <div className="row">
        {(["from", "to"] as const).map((k) => (
          <label key={k}>
            {k === "from" ? "Источник" : "Получатель"}
            <select
              value={edge[k]}
              onChange={(e) => update({ [k]: e.target.value })}
            >
              {nodes.map((n) => <option key={n}>{n}</option>)}
            </select>
          </label>
        ))}
        <label>
          Порт<input
            type="number"
            min={1}
            max={65535}
            value={edge.port || ""}
            required
            onChange={(e) => update({ port: Number(e.target.value) })}
          />
        </label>
        <label>
          Протокол<select
            value={edge.protocol}
            onChange={(e) => update({ protocol: e.target.value })}
          >
            {["TCP", "UDP", "SCTP"].map((p) => <option key={p}>{p}</option>)}
          </select>
        </label>
        <button type="submit">Проверить</button>
      </div>
      {probe && (
        <div role="status">
          {row
            ? (
              <>
                <p>
                  <b>{pair(row.before)}{changes && " → " + pair(row.after)}</b>
                </p>
                {row.example && (
                  <Evidence sample={row.example} compare={!!changes} />
                )}
              </>
            )
            : result.error || "Расчёт…"}
        </div>
      )}
    </form>
  );
}

export function Access(
  { model, comparison, nodes, result, close, replicas }: {
    replicas?: string[];
    model: Model;
    comparison: Model;
    nodes: Resource[];
    result: Result;
    close: () => void;
  },
) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    ref.current?.showModal();
  }, []);
  const [draft, setDraft] = useState<Proposed[]>();
  const [error, setError] = useState("");
  const probeNodes = Array.from(
    new Set([...nodes.map((n) => n.id), ...replicas || []]),
  );
  const simulation = useReach(draft ? comparison : undefined, draft);
  return (
    <dialog className="access" ref={ref} onCancel={close}>
      <div className="row spread">
        <h2>Сетевая достижимость</h2>
        <button type="button" onClick={close}>Закрыть</button>
      </div>
      <p>
        Политик в исходной модели {model.policies.length}. {model.snapshot
          ? "Используются поды из снимка."
          : "Учитываются политики из YAML."}
      </p>
      {!!nodes.length && (
        <>
          <button
            type="button"
            aria-pressed={!!draft}
            onClick={async () => {
              if (draft) {
                setDraft(undefined);
                return;
              }
              try {
                setError("");
                setDraft(
                  await post<Proposed[]>("preview", {
                    nodes,
                    edges: model.edges,
                  }),
                );
              } catch (e) {
                setError((e as Error).message);
              }
            }}
          >
            {draft
              ? "Вернуться к текущим правилам"
              : "Смоделировать политики графа"}
          </button>
          {error && <p role="alert">{error}</p>}
          {draft && (
            <p>
              Моделируется весь черновик. Политики с теми же именами заменены в
              модели, остальные сохранены. Проверяются также удалённые стрелки и
              загруженные наблюдения трафика. Записи в кластер нет.
            </p>
          )}
        </>
      )}
      {!!probeNodes.length && (
        <Probe
          key={String(!!draft)}
          model={model}
          nodes={probeNodes}
          changes={draft}
        />
      )}
      <Impact result={draft ? simulation : result} compare={!!draft} />
    </dialog>
  );
}
