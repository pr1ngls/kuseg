import { Comparison } from "./Reach.tsx";
import type { Model } from "./reach.ts";
import {
  createContext,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { parseDocument, stringify } from "yaml";
import type { Snapshot } from "./Cluster.tsx";
import { post } from "./model.ts";

export type Policy = {
  apiVersion?: string;
  kind?: string;
  metadata: { name: string; namespace: string; resourceVersion?: string };
  spec: Record<string, unknown>;
};
export type Candidate = { policy: Policy; generated: boolean } | {
  undo: string;
  name: string;
};
type Plan = {
  id: string;
  context: string;
  namespace: string;
  name: string;
  action: "create" | "update" | "delete" | "restore";
  before: Policy["spec"] | null;
  after: Policy["spec"] | null;
  expires: string;
};
export type Receipt = {
  undo?: string;
  expires?: string;
  version?: string;
  spec?: Policy["spec"];
};
const actions = {
  create: "Создание",
  update: "Изменение",
  delete: "Удаление",
  restore: "Восстановление",
};
export const Editor = createContext<
  ((candidate: Candidate) => void) | undefined
>(undefined);

export function ChoosePolicy(
  { policies, generated = false }: { policies: Policy[]; generated?: boolean },
) {
  const edit = useContext(Editor);
  const [index, select] = useState(0);
  if (!edit || !policies.length) return null;
  return (
    <div className="row choosePolicy">
      <select
        aria-label="Политика для изменения"
        value={index}
        onChange={(e) => select(Number(e.target.value))}
      >
        {policies.map(({ metadata, spec }, i) => {
          const selector = spec.podSelector as {
            matchLabels?: Record<string, string>;
          } | undefined;
          const labels = Object.entries(selector?.matchLabels || {}).map((
            [k, v],
          ) => k + "=" + v).join(", ");
          return (
            <option key={metadata.name} value={i}>
              {metadata.name}
              {labels && " · " + labels}
            </option>
          );
        })}
      </select>
      <button
        type="button"
        onClick={() => edit({ policy: policies[index], generated })}
      >
        {generated ? "Подготовить изменение" : "Редактировать политику"}
      </button>
    </div>
  );
}

export function Change(
  { source, candidate, close, done, model }: {
    model: Model;
    source: Snapshot;
    candidate: Candidate;
    close: () => void;
    done: (name: string, receipt: Receipt) => void;
  },
) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    ref.current?.showModal();
  }, []);
  const rollback = "undo" in candidate;
  const name = rollback ? candidate.name : candidate.policy.metadata.name;
  const { context, namespace } = source;
  const [yaml, setYaml] = useState(() =>
    rollback ? "" : stringify(candidate.policy.spec)
  );
  const [token, setToken] = useState("");
  const [plan, setPlan] = useState<Plan>();
  const changes = useMemo(
    () => plan ? [{ metadata: { name, namespace }, spec: plan.after }] : [],
    [name, namespace, plan],
  );
  const [typed, type] = useState("");
  const [approved, approve] = useState(false);
  const [busy, wait] = useState(false);
  const [error, setError] = useState("");
  function reset() {
    setPlan(undefined);
    type("");
    approve(false);
    setError("");
  }
  async function prepare() {
    if (busy) return;
    wait(true);
    reset();
    try {
      let next: Plan;
      if (rollback) {
        next = await post<Plan>(
          "cluster/rollback",
          { id: candidate.undo },
          undefined,
          token,
        );
      } else {
        const doc = parseDocument(yaml);
        if (doc.errors.length || doc.warnings.length) {
          throw new Error((doc.errors[0] || doc.warnings[0]).message);
        }
        const spec = doc.toJS({ maxAliasCount: 0 });
        if (
          !spec?.podSelector ||
          candidate.policy.metadata.namespace !== namespace
        ) {
          throw new Error(
            "Введите содержимое spec с полем podSelector для выбранного namespace.",
          );
        }
        const version = source.policies.find((p) => p.metadata.name === name)
          ?.metadata.resourceVersion;
        next = await post<Plan>(
          "cluster/plan",
          {
            context,
            namespace,
            name,
            version,
            generated: candidate.generated,
            spec,
          },
          undefined,
          token,
        );
      }
      if (
        next.name !== name || next.context !== context ||
        next.namespace !== namespace
      ) throw new Error("Цель плана отличается от выбранной политики.");
      setPlan(next);
      ref.current?.scrollTo(0, 0);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      wait(false);
    }
  }
  async function apply() {
    if (busy || !plan || !approved || typed !== namespace) return;
    wait(true);
    try {
      const result = await post<Receipt>(
        "cluster/confirm",
        { id: plan.id, approved, namespace: typed },
        undefined,
        token,
      );
      done(name, result);
    } catch (e) {
      reset();
      setError(
        (e instanceof Error ? e.message : String(e)) +
          " Перед повтором проверьте состояние в кластере.",
      );
    } finally {
      wait(false);
    }
  }
  return (
    <dialog
      className="change"
      ref={ref}
      aria-labelledby="change-title"
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) close();
      }}
    >
      <div className="row spread">
        <h2 id="change-title">
          {rollback ? "Откат NetworkPolicy" : "Редактор NetworkPolicy"}
        </h2>
        <button type="button" disabled={busy} onClick={close}>Закрыть</button>
      </div>
      <p>
        Контекст <b>{context}</b> · namespace <b>{namespace}</b> ·{" "}
        <code>{name}</code>
      </p>
      <p className="warning">
        Правила могут прервать связь между подами или открыть доступ. Проверьте
        селекторы, порты и DNS. Проверка API не проверяет трафик.
      </p>
      {!plan
        ? (
          <>
            {!rollback && (
              <label>
                Содержимое spec · YAML
                <textarea
                  spellCheck={false}
                  rows={13}
                  disabled={busy}
                  value={yaml}
                  onChange={(e) => setYaml(e.target.value)}
                />
              </label>
            )}
            <label>
              Ключ записи KuSeg
              <input
                type="password"
                autoComplete="off"
                disabled={busy}
                value={token}
                onChange={(e) => setToken(e.target.value.trim())}
              />
            </label>
            <p>
              Локальный ключ на macOS можно скопировать командой{" "}
              <code>pbcopy &lt; ~/.config/kuseg/write-token</code>
            </p>
            <button type="button" disabled={!token || busy} onClick={prepare}>
              {busy
                ? "Проверка…"
                : rollback
                ? "Показать план отката"
                : "Проверить в Kubernetes (dry-run)"}
            </button>
          </>
        )
        : (
          <>
            <p>
              <b>{actions[plan.action]} NetworkPolicy</b> · План до{" "}
              {new Date(plan.expires).toLocaleTimeString("ru-RU")}
            </p>
            {plan.action === "create" && (
              <p>
                Новая метка <code>app.kubernetes.io/managed-by=kuseg</code>
              </p>
            )}
            <div className="comparison">
              <div>
                Сейчас ·
                spec<pre>{plan.before?stringify(plan.before):"Политики нет"}</pre>
              </div>
              <div>
                После ·
                spec<pre>{plan.after?stringify(plan.after):"Политика будет удалена"}</pre>
              </div>
            </div>
            <p>
              Прогноз для одной политики по снимку в{" "}
              {source.time}. Учитываются также удалённые стрелки и загруженные
              наблюдения трафика.
            </p>
            <Comparison model={model} changes={changes} />
            <label>
              Введите namespace <b>{namespace}</b> для подтверждения
              <input
                autoComplete="off"
                disabled={busy}
                value={typed}
                onChange={(e) => type(e.target.value)}
              />
            </label>
            <label className="row">
              <input
                type="checkbox"
                checked={approved}
                disabled={busy}
                onChange={(e) => approve(e.target.checked)}
              />Подтверждаю изменение в кластере {context}
            </label>
            <div className="row spread">
              <button type="button" disabled={busy} onClick={reset}>
                Назад
              </button>
              <button
                type="button"
                disabled={busy || typed !== namespace || !approved}
                onClick={apply}
              >
                {busy
                  ? "Выполнение…"
                  : rollback
                  ? "Подтвердить откат"
                  : "Применить в кластере"}
              </button>
            </div>
          </>
        )}
      {error && <p className="notice" role="alert">{error}</p>}
    </dialog>
  );
}
