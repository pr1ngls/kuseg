import { ObservedReview } from "./TrafficReview.tsx";
import { reviewTraffic } from "./trafficReview.ts";
import { useReach } from "./Reach.tsx";
import type { Model } from "./reach.ts";
import type { TrafficReport } from "./traffic.ts";
import type { Graph, Link } from "./model.ts";
import { ChoosePolicy, type Policy } from "./Change.tsx";
import { useEffect, useMemo, useRef, useState } from "react";
import type { Snapshot } from "./Cluster.tsx";
import { serialize } from "./yaml.ts";

type Rule = {
  index: number;
  peers?: "any" | "namespaces" | "local" | "cidr" | "cidrExcept";
  ports?: "any" | "protocol";
};
type Finding = {
  direction: "ingress" | "egress";
  high: boolean;
  count: number;
  policy?: string;
  mask: string;
  rules?: Rule[];
  drafts?: { node: string; policy: Policy }[];
};
export type Report = {
  pods: { name: string; node: string }[];
  excluded: number;
  incomplete: boolean;
  findings: Finding[];
};

function action(f: Finding) {
  const incoming = f.direction === "ingress";
  return f.policy
    ? "Сузить " + (incoming ? "входящие" : "исходящие") + " правила " + f.policy
    : "Ограничить " + (incoming ? "входящий" : "исходящий") + " трафик";
}
function summary(report: Report, blocked: number) {
  const tail = blocked ? " · запрещено связей из графа: " + blocked : "";
  if (report.incomplete) {
    return "Часть политик не удалось проверить. Выводы об отсутствии изоляции пропущены." +
      tail;
  }
  if (!report.pods.length) return "Нет подходящих подов для проверки." + tail;
  const first = report.findings[0];
  if (!first) {
    return "Проверенные признаки широкого доступа не найдены." + tail;
  }
  return action(first) + " · затронуто подов " + first.count + tail;
}
export function ReviewBar(
  { report, blocked = 0, show }: {
    report: Report;
    blocked?: number;
    show: () => void;
  },
) {
  return (
    <div className="reviewBar row spread" role="status">
      <span>
        <b>Безопасность</b> · {summary(report, blocked)}
      </span>
      <button type="button" onClick={show}>
        Рекомендации ({report.findings.length})
      </button>
    </div>
  );
}

function RuleAdvice({ rule, incoming }: { rule: Rule; incoming: boolean }) {
  const addresses = {
    any: incoming ? "Источник не ограничен." : "Получатель не ограничен.",
    local: "Разрешены все поды в этом пространстве имён.",
    namespaces: "Разрешены поды из всех пространств имён.",
    cidr: "Указана сеть /0 без исключений.",
    cidrExcept:
      "Указана сеть /0 с исключениями. Проверьте оставшийся диапазон.",
  };
  const path = "spec." + (incoming ? "ingress" : "egress") + "[" + rule.index +
    "]";
  return (
    <li>
      <code>{path}</code>
      {rule.peers && (
        <div>
          {addresses[rule.peers]} Уточните{" "}
          <code>{incoming ? "from" : "to"}</code>.{" "}
          {rule.peers.startsWith("cidr")
            ? "Оставьте только необходимые подсети."
            : "Задайте метки нужных подов и их пространств имён в одном элементе."}
        </div>
      )}
      {rule.ports && (
        <div>
          {rule.ports === "any"
            ? "Порты не ограничены."
            : "Для одного из протоколов разрешены все порты."} Укажите в{" "}
          <code>ports</code> нужные протоколы и порты получателя.
        </div>
      )}
    </li>
  );
}

function Details({ source, f }: { source: Snapshot; f: Finding }) {
  const [query, search] = useState("");
  const [selected, select] = useState(0);
  const incoming = f.direction === "ingress";
  const [shown, show] = useState(50);
  const mask = atob(f.mask);
  const pods = source.review.pods.filter((p, i) =>
    (mask.charCodeAt(i >> 3) & (1 << (i % 8))) !== 0 &&
    (p.name + " " + p.node).toLowerCase().includes(query.toLowerCase())
  );
  const policy = source.policies.find((p) => p.metadata.name === f.policy);
  const drafts = f.drafts || [];
  const draft = drafts[selected];
  return (
    <div className="advice">
      {f.policy
        ? (
          <>
            <p>
              Проверьте назначение правила перед сужением. Другие NetworkPolicy
              могут разрешать тот же трафик.
            </p>
            <ul>
              {f.rules?.map((r) => (
                <RuleAdvice key={r.index} incoming={incoming} rule={r} />
              ))}
            </ul>
            {policy && (
              <details>
                <summary>Посмотреть действующую политику</summary>
                <ChoosePolicy policies={[policy]} />
                <pre>{serialize([policy])}</pre>
              </details>
            )}
          </>
        )
        : (
          <>
            <p>
              Ни одна NetworkPolicy не выбирает эти поды для{" "}
              {incoming ? "входящего" : "исходящего"} трафика.{" "}
              Создайте политику для каждой группы подов с общими требованиями.
              {" "}
              {incoming
                ? "Перечислите нужных клиентов и порты приложения. Проверьте обращения от Ingress-контроллера."
                : "Укажите получателей и порты. Учтите DNS, внешние сервисы и обращения к API."}
            </p>
            {draft && (
              <details>
                <summary>
                  Черновики по зависимостям ({drafts.length})
                </summary>
                <label>
                  Узел
                  <select
                    value={selected}
                    onChange={(e) => select(Number(e.target.value))}
                  >
                    {drafts.map((d, i) => (
                      <option key={d.node} value={i}>{d.node}</option>
                    ))}
                  </select>
                </label>
                <p className="warning">
                  Это неполный пример. Учтены только связи из конфигураций в
                  снимке. Перед использованием проверьте DNS, внешние
                  зависимости и фактический трафик.
                </p>
                <ChoosePolicy policies={[draft.policy]} generated />
                <pre>{serialize([draft.policy])}</pre>
                <a
                  download={"kuseg-" + f.direction + "-" +
                    draft.node.split("/").at(-1) + ".yaml"}
                  href={"data:application/yaml;charset=utf-8," +
                    encodeURIComponent(serialize([draft.policy]))}
                >
                  Скачать черновик YAML
                </a>
              </details>
            )}
            <p>
              Черновик доступен только при известных связях, однозначных метках
              и отсутствии изоляции у всех реплик в этом направлении.
            </p>
          </>
        )}
      <details>
        <summary>Затронутые поды ({f.count})</summary>
        <input
          type="search"
          aria-label="Найти под или контроллер"
          placeholder="Найти под или контроллер"
          value={query}
          onChange={(e) => {
            search(e.target.value);
            show(50);
          }}
        />
        <p>Найдено {pods.length}. Показано {Math.min(shown, pods.length)}.</p>
        <ul>
          {pods.slice(0, shown).map((p) => (
            <li key={p.name}>
              <code>{p.name}</code> · {p.node}
            </li>
          ))}
        </ul>
        {pods.length > shown && (
          <button
            type="button"
            onClick={() => show(shown + 50)}
          >
            Ещё поды
          </button>
        )}
      </details>
    </div>
  );
}

export function Review(
  {
    source,
    close,
    graph,
    model,
    traffic,
    add,
    showTraffic,
  }: {
    source: Snapshot;
    close: () => void;
    model: Model;
    graph: Graph;
    traffic?: TrafficReport;
    add: (edge: Link) => void;
    showTraffic: () => void;
  },
) {
  const ref = useRef<HTMLDialogElement>(null);
  const [filter, set] = useState("all");
  const [limit, more] = useState(20);
  useEffect(() => {
    ref.current?.showModal();
  }, []);
  const observed = useMemo(
    () =>
      traffic?.flows.length
        ? { ...model, edges: traffic.flows.map((f) => f.edge) }
        : undefined,
    [model, traffic],
  );
  const result = useReach(observed);
  const trafficReview = useMemo(
    () =>
      traffic ? reviewTraffic(graph.edges, traffic, result.data) : undefined,
    [graph.edges, traffic, result.data],
  );
  const r = source.review;
  const findings = r.findings.filter((f) =>
    filter === "all" || filter === f.direction || (filter === "high" && f.high)
  );
  return (
    <dialog
      className="review"
      ref={ref}
      onCancel={close}
      aria-labelledby="review-title"
    >
      <div className="row spread">
        <h2 id="review-title">Рекомендации по безопасности</h2>
        <button type="button" onClick={close}>Закрыть</button>
      </div>
      <p>{source.context} / {source.namespace} · Снимок в {source.time}</p>
      <p>
        Проверено подов {r.pods.length} · Пропущено {r.excluded}{" "}
        (hostNetwork или завершены) · Политик {source.policies.length}
      </p>
      <ObservedReview
        graph={graph}
        traffic={traffic}
        review={trafficReview}
        loading={!!observed && !result.data && !result.error}
        error={result.error}
        add={add}
        show={showTraffic}
      />
      {!!source.blocked?.length && (
        <section className="blocked">
          <h3>Связи из графа запрещены политиками ({source.blocked.length})</h3>
          <p className="warning">
            Для этих зависимостей из конфигураций нет ни одной разрешённой пары
            реплик. Заблокированный трафик обычно не попадает в conntrack.
            Проверьте селекторы, порты и направления правил.
          </p>
          <ul>
            {source.blocked.slice(0, 40).map((b) => (
              <li key={b.edge.from + "|" + b.edge.to + "|" + b.edge.port + "|" +
                b.edge.protocol}>
                <code>{b.edge.from} → {b.edge.to}</code> · {b.edge.port}
                /{b.edge.protocol}
                {b.example && (
                  <details>
                    <summary>Пример решения</summary>
                    <div>
                      {b.example.from} → {b.example.to} · {b.example.port}
                      /{b.example.protocol}
                    </div>
                    <div>{b.example.before}</div>
                  </details>
                )}
              </li>
            ))}
          </ul>
        </section>
      )}
      <h3>Правила NetworkPolicy ({r.findings.length})</h3>
      <p>
        Раздел ниже учитывает правила из снимка. Приоритет отражает широту
        разрешений. Дополнительные правила CNI не учтены.
      </p>
      {(r.incomplete || !r.findings.length) && (
        <p className="warning">
          {summary(r, source.blocked?.length ?? 0)}
        </p>
      )}
      {r.findings.length > 0 && (
        <>
          <label>
            Показать
            <select
              value={filter}
              onChange={(e) => {
                set(e.target.value);
                more(20);
              }}
            >
              <option value="all">Все ({r.findings.length})</option>
              <option value="high">
                Высокий приоритет ({r.findings.filter((f) => f.high).length})
              </option>
              <option value="ingress">Входящий трафик</option>
              <option value="egress">Исходящий трафик</option>
            </select>
          </label>
          {!findings.length && <p>Подходящих рекомендаций нет.</p>}
          {findings.slice(0, limit).map((f) => (
            <FindingRow
              key={f.direction + "/" + f.policy}
              source={source}
              f={f}
            />
          ))}
          {findings.length > limit && (
            <button
              type="button"
              onClick={() => more(limit + 20)}
            >
              Показать ещё
            </button>
          )}
        </>
      )}
    </dialog>
  );
}

function FindingRow({ source, f }: { source: Snapshot; f: Finding }) {
  const [expanded, setExpanded] = useState(false);
  return (
    <details
      className="finding"
      onToggle={(e) => setExpanded(e.currentTarget.open)}
    >
      <summary>
        <b>{f.high ? "Высокий" : "Средний"}</b> · {action(f)} · {f.direction}
        {" "}
        · Подов {f.count}
      </summary>
      {expanded && <Details source={source} f={f} />}
    </details>
  );
}
