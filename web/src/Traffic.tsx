import { Freshness } from "./TrafficReview.tsx";
import { useEffect, useMemo, useRef, useState } from "react";
import type { Snapshot } from "./Cluster.tsx";
import { type Graph, key, type Link, post } from "./model.ts";
import { type Model, status } from "./reach.ts";
import { useReach } from "./Reach.tsx";
import {
  type Counter,
  mergeTraffic,
  rate,
  type TrafficReport,
} from "./traffic.ts";

function date(s?: string) {
  return s ? new Date(s).toLocaleString("ru-RU") : "—";
}
function bytes(n?: number) {
  if (n === undefined) return "—";
  const units = ["Б", "КиБ", "МиБ", "ГиБ", "ТиБ"];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return n.toLocaleString("ru-RU", { maximumFractionDigits: 2 }) + " " +
    units[i];
}
function Stats(
  { rows, previous }: { rows: Counter[]; previous: Map<string, Counter> },
) {
  const [limit, more] = useState(40);
  const sorted = rows.slice().sort((a, b) => b.rx + b.tx - a.rx - a.tx);
  return (
    <>
      <h3>Счётчики подов · kubelet</h3>
      <p>
        Объём на основном сетевом интерфейсе. Скорость появится после двух
        разных замеров. Прочерк означает, что измерений недостаточно.
      </p>
      <div className="tableWrap">
        <table>
          <thead>
            <tr>
              <th>Под</th>
              <th>Получено</th>
              <th>Отправлено</th>
              <th>Вход / с</th>
              <th>Выход / с</th>
              <th>Замер</th>
            </tr>
          </thead>
          <tbody>
            {sorted.slice(0, limit).map((c) => (
              <tr key={c.pod}>
                <td>{c.pod}</td>
                <td>{bytes(c.rx)}</td>
                <td>{bytes(c.tx)}</td>
                <td>{bytes(rate(previous.get(c.pod), c, "rx"))}</td>
                <td>{bytes(rate(previous.get(c.pod), c, "tx"))}</td>
                <td>{date(c.at)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {rows.length > limit && (
        <button
          type="button"
          onClick={() => more(limit + 40)}
        >
          Ещё поды
        </button>
      )}
    </>
  );
}

function Flows(
  { report, model, graph, add }: {
    report: TrafficReport;
    model: Model;
    graph: Graph;
    add: (edge: Link) => void;
  },
) {
  const [search, filter] = useState("");
  const [limit, more] = useState(40);
  const { flows } = report;
  const known = new Set(graph.edges.map(key));
  const nodes = new Set(graph.nodes.map((n) => n.id));
  const observed = useMemo(
    () =>
      flows.length ? { ...model, edges: flows.map((f) => f.edge) } : undefined,
    [model, flows],
  );
  const result = useReach(observed);
  const verdicts = new Map(
    result.data?.rows.map((r) => [key(r.edge), status(r.before)]),
  );
  const rows = flows.filter((f) =>
    key(f.edge).toLowerCase().includes(search.toLowerCase())
  );
  const confirmed = new Set(
    flows.filter((f) => f.tracked + f.forwarded > 0).map((f) => key(f.edge)),
  );
  const unseen = graph.edges.filter((e) => !confirmed.has(key(e)));
  return (
    <>
      <h3>Внутри пространства имён · {flows.length}</h3>
      {report.source === "hubble"
        ? (
          <p>
            Hubble · {date(report.first)} —{" "}
            {date(report.last)}. Считаются события, включая повторные наблюдения
            одного потока. Ответы пропущены ({report.replies}).
          </p>
        )
        : (
          <p>
            conntrack · {date(report.first)} — {date(report.last)} · Замеров
            {" "}
            {report.history?.length}. Хранятся до 30 разных снимков за последние
            15 минут наблюдения. Для каждой связи указан максимум записей в
            одном снимке, включая недавно завершённые соединения.
          </p>
        )}
      <p>
        Без соответствия снимку {report.unmatched} · Пропущено{" "}
        {report.skipped}. Пропуск пакета в точке наблюдения не гарантирует
        доставку. Причиной сброса может быть не только NetworkPolicy.
      </p>
      {result.error && <p role="alert">{result.error}</p>}
      {flows.length > 0
        ? (
          <>
            <input
              type="search"
              aria-label="Поиск по трафику"
              placeholder="Узел, порт или протокол"
              value={search}
              onChange={(e) => {
                filter(e.target.value);
                more(40);
              }}
            />
            <div className="tableWrap">
              <table>
                <thead>
                  <tr>
                    <th>Источник → получатель</th>
                    <th>Порт</th>
                    <th>
                      {report.source === "hubble"
                        ? "Передано / сброшено"
                        : "Максимум · Замеры"}
                    </th>
                    <th>Модель</th>
                    <th>Граф</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.slice(0, limit).map((f) => {
                    const e = f.edge, k = key(e);
                    const allow = f.tracked + f.forwarded > 0;
                    const verdict = verdicts.get(k);
                    return (
                      <tr key={k}>
                        <td>
                          {e.from} → {e.to}
                          <br />
                          <small>{date(f.first)} — {date(f.last)}</small>
                        </td>
                        <td>{e.port}/{e.protocol}</td>
                        <td>
                          {report.source === "hubble"
                            ? f.forwarded + " / " + f.dropped
                            : f.tracked + " · " + f.samples + "/" +
                              report.history?.length}
                        </td>
                        <td>
                          {verdict || "—"}
                          {allow && verdict === "Запрещено" && (
                            <strong>· проверить расхождение</strong>
                          )}
                        </td>
                        <td>
                          {known.has(k)
                            ? "Есть"
                            : !allow
                            ? "Только сбросы"
                            : nodes.has(e.from) && nodes.has(e.to)
                            ? (
                              <button
                                type="button"
                                onClick={() => add(e)}
                              >
                                Добавить связь
                              </button>
                            )
                            : "Нет узла"}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
            {rows.length > limit && (
              <button
                type="button"
                onClick={() => more(limit + 40)}
              >
                Ещё связи
              </button>
            )}
          </>
        )
        : <p>Соединений между подами в выборке нет.</p>}
      {unseen.length > 0 && (
        <details>
          <summary>
            Связи графа без подтверждения в выборке ({unseen.length})
          </summary>
          <p>
            Короткие и редкие подключения могли не попасть в выборку. Проверьте
            их перед изменением правил.
          </p>
          {unseen.slice(0, 100).map((e) => (
            <div key={key(e)}>{e.from} → {e.to} · {e.port}/{e.protocol}</div>
          ))}
        </details>
      )}
      <p>
        Новые наблюдения показаны на графе пунктиром и учитываются при оценке
        последствий правок. В черновик правил они попадают только после
        добавления связи в граф.
      </p>
      {!!report.outside?.length && (
        <>
          <h3>Вторая сторона за пределами снимка</h3>
          <p>
            Только последний снимок. Возможны проверки узла, другие пространства
            имён и внешние вызовы. TIME_WAIT означает завершённое
            TCP-соединение. Показаны первые 100 групп.
          </p>
          <div className="tableWrap">
            <table>
              <thead>
                <tr>
                  <th>Под</th>
                  <th>Направление</th>
                  <th>Порт назначения</th>
                  <th>Состояние</th>
                  <th>Записей</th>
                </tr>
              </thead>
              <tbody>
                {report.outside.slice(0, 100).map((o, i) => (
                  <tr key={i}>
                    <td>{o.pod}</td>
                    <td>{o.direction === "in" ? "Вход" : "Выход"}</td>
                    <td>{o.port}/{o.protocol}</td>
                    <td>{o.state}</td>
                    <td>{o.count}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </>
  );
}

export function Traffic({ source, graph, model, report, update, close, add }: {
  source: Snapshot;
  graph: Graph;
  model: Model;
  report?: TrafficReport;
  update: (report?: TrafficReport) => void;
  close: () => void;
  add: (edge: Link) => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const active = useRef<AbortController>();
  const [automatic, toggle] = useState(!report || report.source !== "hubble");
  const [busy, wait] = useState(false);
  const [error, setError] = useState("");
  const [previous, save] = useState(new Map<string, Counter>());
  async function load(file?: File) {
    if (active.current) return;
    const controller = new AbortController();
    active.current = controller;
    wait(true);
    setError("");
    try {
      if (file && file.size > 8 * 1024 * 1024) {
        throw new Error("Журнал больше 8 МиБ.");
      }
      if (file) toggle(false);
      const next = await post<TrafficReport>("traffic", {
        snapshot: source.modelId,
        log: await file?.text(),
      }, controller.signal);
      if (controller.signal.aborted) return;
      save(new Map(report?.counters?.map((c) => [c.pod, c])));
      update(mergeTraffic(report, next));
    } catch (e) {
      if (!controller.signal.aborted) setError((e as Error).message);
    } finally {
      active.current = undefined;
      wait(false);
    }
  }
  useEffect(() => {
    ref.current?.showModal();
    if (automatic) void load();
    return () => active.current?.abort();
  }, []);
  useEffect(() => {
    if (!automatic || busy) return;
    const timer = setTimeout(() => void load(), 15000);
    return () => clearTimeout(timer);
  }, [automatic, busy, report]);
  return (
    <dialog className="traffic" ref={ref} onCancel={close}>
      <div className="row spread">
        <h2>Сетевой трафик</h2>
        <button type="button" onClick={close}>Закрыть</button>
      </div>
      <p>
        {source.context} / {source.namespace} · Снимок подов в {source.time}
      </p>
      <div className="row tools">
        <button type="button" disabled={busy} onClick={() => load()}>
          {busy ? "Чтение…" : "Обновить данные"}
        </button>
        <label className="row">
          <input
            type="checkbox"
            checked={automatic}
            onChange={(e) => toggle(e.target.checked)}
          />Каждые 15 с
        </label>
        <input
          hidden
          ref={input}
          type="file"
          accept=".json,.jsonl,.ndjson"
          onChange={(e) => {
            const f = e.target.files?.[0];
            e.target.value = "";
            if (f) void load(f);
          }}
        />
        <button
          type="button"
          disabled={busy}
          onClick={() => input.current?.click()}
        >
          Загрузить Hubble JSONL
        </button>
        <button
          type="button"
          disabled={busy || !report}
          onClick={() => {
            toggle(false);
            update(undefined);
            save(new Map());
            setError("");
          }}
        >
          Очистить
        </button>
      </div>
      <details>
        <summary>Источники и обновление</summary>
        <p>
          В открытом окне KuSeg читает счётчики kubelet и последний файл
          conntrack. Для свежих снимков локального kind в каталоге KuSeg
          запустите в терминале
        </p>
        {/^kind-[a-z0-9][a-z0-9.-]*$/.test(source.context) && (
          <pre>python3 scripts/observe-kind.py --context {source.context} --namespace {source.namespace} --interval 15</pre>
        )}
        <p>
          Вместо этого можно импортировать файл Hubble только из выбранного
          кластера. Не загружайте конфиденциальные данные. Журнал отправляется
          локальному серверу, импорт останавливает опрос. Обновление заменит
          журнал данными kubelet и conntrack.
        </p>
      </details>
      {error && (
        <p role="alert" className="notice">
          {error} Показаны последние доступные данные.
        </p>
      )}
      {report?.warnings?.map((w) => <p className="warning" key={w}>{w}</p>)}
      {report && <Freshness report={report} />}
      {!!report?.counters?.length && (
        <Stats rows={report.counters} previous={previous} />
      )}
      {report && report.source !== "none" && (
        <Flows graph={graph} model={model} report={report} add={add} />
      )}
    </dialog>
  );
}
