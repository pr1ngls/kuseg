import { useEffect, useState } from "react";
import { type Graph, key, type Link } from "./model.ts";
import { stale, type TrafficReport } from "./traffic.ts";
import { filterLinks, type TrafficReview } from "./trafficReview.ts";

const advice = {
  conflict: [
    "Трафик при запрете в модели",
    "Сверьте время события и версию политики. Проверьте применение правил сетевым плагином и порт после трансляции Service.",
  ],
  drops: [
    "Зафиксированы сбросы",
    "Проверьте причину сброса в Hubble и назначение вызова. Сброс сам по себе не обосновывает новое разрешение.",
  ],
  partial: [
    "Доступ различается между репликами",
    "В разделе «Достижимость» выберите конкретные поды и проверьте селекторы обоих направлений.",
  ],
  unknown: [
    "Недостаточно данных",
    "Проверьте состав реплик, метки пространств имён и правила ipBlock.",
  ],
  missing: [
    "Связь отсутствует в графе",
    "Уточните назначение вызова. Если связь нужна приложению, добавьте её в граф до генерации правил.",
  ],
};

export function Freshness({ report }: { report: TrafficReport }) {
  const [now, set] = useState(Date.now);
  useEffect(() => {
    if (report.source !== "conntrack") return;
    const timer = setInterval(() => set(Date.now()), 5000);
    return () => clearInterval(timer);
  }, [report.source]);
  return stale(report, now)
    ? (
      <p className="warning">
        Проверьте время последнего снимка conntrack. Оно отличается от текущего
        более чем на минуту. Обновите наблюдения перед изменением политик.
      </p>
    )
    : null;
}

export function ObservedReview(
  { traffic, review, graph, add, show, loading, error }: {
    traffic?: TrafficReport;
    review?: TrafficReview;
    graph: Graph;
    add: (edge: Link) => void;
    show: () => void;
    loading: boolean;
    error?: string;
  },
) {
  const [limit, more] = useState(25);
  const nodes = new Set(graph.nodes.map((n) => n.id));
  const date = (s?: string) => s ? new Date(s).toLocaleString("ru-RU") : "—";
  return (
    <section className="observedReview">
      <div className="row spread">
        <h3>Проверка по трафику</h3>
        <button type="button" onClick={show}>Открыть трафик</button>
      </div>
      {!traffic || traffic.source === "none" || !review
        ? (
          <p>
            Для сопоставления связей загрузите conntrack или журнал Hubble. По
            счётчикам байтов нельзя определить получателя.
          </p>
        )
        : (
          <>
            <p>
              {traffic.source === "hubble" ? "Hubble" : "conntrack"} ·{" "}
              {date(traffic.first)} — {date(traffic.last)} · Связей в выборке
              {" "}
              {traffic.flows.length}
            </p>
            <Freshness report={traffic} />
            {review.outside > 0 && (
              <p className="warning">
                В последнем снимке {review.outside}{" "}
                записей с неизвестной второй стороной. Перед изоляцией проверьте
                порты, обращения из других пространств и проверки узлов. Эти
                записи нельзя автоматически привязать к стрелкам.
              </p>
            )}
            {error && <p role="alert">{error}</p>}
            {loading ? <p>Сопоставление с политиками…</p> : (
              <>
                {review.findings.length === 0 && (
                  <p>
                    {traffic.flows.length
                      ? "Для сопоставленных связей расхождений не найдено."
                      : "Внутренних связей в выборке нет. Проверить разрешения по трафику пока нельзя."}
                  </p>
                )}
                {review.findings.slice(0, limit).map(
                  ({ flow: f, category, verdict, inGraph }) => {
                    const e = f.edge;
                    return (
                      <details key={key(e)} className="finding">
                        <summary>
                          <b>{advice[category][0]}</b> · {e.from} → {e.to} ·
                          {" "}
                          {e.port}/{e.protocol}
                        </summary>
                        <div className="advice">
                          <p>
                            Модель · {verdict} ·{" "}
                            {inGraph ? "Есть в графе" : "Нет в графе"}
                          </p>
                          <p>
                            {traffic.source === "hubble"
                              ? "Передано " + f.forwarded + " · Сброшено " +
                                f.dropped
                              : "Замеров со связью " + f.samples + " из " +
                                traffic.history?.length +
                                " · Максимум записей " + f.tracked}{" "}
                            · Последнее наблюдение {date(f.last)}
                          </p>
                          <p>{advice[category][1]}</p>
                          {category === "missing" && nodes.has(e.from) &&
                            nodes.has(e.to) && (
                            <button
                              type="button"
                              onClick={() => add(e)}
                            >
                              Добавить в локальный граф
                            </button>
                          )}
                        </div>
                      </details>
                    );
                  },
                )}
                {review.findings.length > limit && (
                  <button
                    type="button"
                    onClick={() => more(limit + 25)}
                  >
                    Ещё рекомендации
                  </button>
                )}
              </>
            )}
            {!!review.unobserved.length && (
              <Unobserved edges={review.unobserved} />
            )}
          </>
        )}
    </section>
  );
}

function Unobserved({ edges }: { edges: Link[] }) {
  const [query, setQuery] = useState("");
  const [limit, setLimit] = useState(100);
  const matches = filterLinks(edges, query);
  return (
    <details className="finding">
      <summary>Без подтверждения в выборке ({edges.length})</summary>
      <p>
        Проверьте более длинный период и редкие операции. Отсутствие
        наблюдений не служит основанием для удаления правил.
      </p>
      <label>
        Поиск по источнику, получателю, порту и протоколу{" "}
        <input
          type="search"
          placeholder="web api 443/TCP"
          value={query}
          onChange={(event) => {
            setQuery(event.target.value);
            setLimit(100);
          }}
        />
      </label>
      <p role="status">
        {matches.length
          ? `Показано ${Math.min(limit, matches.length)} из ${matches.length}`
          : "Связей по запросу не найдено."}
      </p>
      {matches.slice(0, limit).map((e) => (
        <div key={key(e)}>
          {e.from} → {e.to} · {e.port}/{e.protocol}
        </div>
      ))}
      {matches.length > limit && (
        <button type="button" onClick={() => setLimit(limit + 100)}>
          Показать ещё {Math.min(100, matches.length - limit)}
        </button>
      )}
    </details>
  );
}
