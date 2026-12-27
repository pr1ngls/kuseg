import type { TrafficReport } from "./traffic.ts";
import { ChoosePolicy, type Policy } from "./Change.tsx";
import type { Report } from "./Review.tsx";
import { useEffect, useRef, useState } from "react";
import { post, type Link, type Project } from "./model.ts";
import { serialize } from "./yaml.ts";

type Context = { name: string; namespace: string; current: boolean };
export type Blocked = {
  edge: Link;
  example?: {
    from: string;
    to: string;
    port: number;
    protocol: string;
    before: string;
    after: string;
  };
};
export type Snapshot = {
  context: string;
  namespace: string;
  policies: Policy[];
  modelId: string;
  canWrite: boolean;
  notice?: string;
  review: Report;
  blocked?: Blocked[];
  time: string;
};
type Props = {
  previous?: Snapshot;
  modified: boolean;
  close: () => void;
  load: (project: Project, source: Snapshot, observations?: TrafficReport) => void;
};

export function Cluster({ previous, modified, close, load }: Props) {
  const ref = useRef<HTMLDialogElement>(null);
  const [options, setOptions] = useState<Context[]>([]);
  const [context, choose] = useState("");
  const [namespace, select] = useState("");
  const [names, list] = useState<string[]>([]);
  const [busy, wait] = useState(true);
  const [error, report] = useState("");
  const pending = useRef<AbortController | null>(null);

  async function run(task: (signal: AbortSignal) => Promise<void>) {
    const controller = new AbortController();
    pending.current = controller;
    wait(true);
    report("");
    try {
      await task(controller.signal);
    } catch (e) {
      if (!controller.signal.aborted) {
        report(e instanceof Error ? e.message : String(e));
      }
    } finally {
      if (!controller.signal.aborted) wait(false);
    }
  }
  function setContext(item: Context) {
    choose(item.name);
    select(
      item.name === previous?.context ? previous.namespace : item.namespace,
    );
    list([]);
    report("");
  }
  function contexts() {
    void run(async (signal) => {
      const data = await post<Context[]>("cluster/contexts", {}, signal);
      setOptions(data);
      setContext(
        data.find((c) => c.name === previous?.context) || data.find((c) =>
          c.current
        ) || data[0],
      );
    });
  }
  useEffect(() => {
    ref.current?.showModal();
    contexts();
    return () => pending.current?.abort();
  }, []);
  function fetchSnapshot() {
    if (
      modified &&
      !globalThis.confirm("Заменить граф и сбросить локальные правки?")
    ) return;
    const selection = { context, namespace: namespace.trim() };
    void run(async (signal) => {
      const { policies, review, canWrite, modelId, blocked, observations, ...project } = await post<
        Project & { observations?: TrafficReport } & Pick<Snapshot, "policies" | "review" | "canWrite" | "modelId" | "blocked">
      >("cluster/snapshot", selection, signal);
      if (!signal.aborted) {
        load(project, {
          ...selection,
          policies,
          canWrite,
          modelId,
          review,
          blocked,
          time: new Date().toLocaleTimeString("ru-RU"),
        }, observations);
      }
    });
  }
  return (
    <dialog
      className="cluster"
      ref={ref}
      onCancel={close}
      aria-labelledby="cluster-title"
    >
      <div className="row spread">
        <h2 id="cluster-title">Kubernetes</h2>
        <button type="button" onClick={close}>Закрыть</button>
      </div>
      <p>
        Загрузка снимка одного пространства имён ничего не меняет в кластере.
        Для записи NetworkPolicy потребуется отдельное подтверждение.
      </p>
      {options.length > 0 && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            fetchSnapshot();
          }}
        >
          <label>
            Контекст
            <select
              disabled={busy}
              value={context}
              onChange={(e) => setContext(options[e.target.selectedIndex])}
            >
              {options.map((c) => (
                <option key={c.name} value={c.name}>{c.name}</option>
              ))}
            </select>
          </label>
          <label htmlFor="namespace">Пространство имён</label>
          <div className="row">
            <input
              id="namespace"
              disabled={busy}
              autoComplete="off"
              required
              maxLength={63}
              list="namespaces"
              value={namespace}
              onChange={(e) => select(e.target.value)}
            />
            <datalist id="namespaces">
              {names.map((n) => <option key={n} value={n} />)}
            </datalist>
            <button
              type="button"
              disabled={busy}
              onClick={() =>
                run(async (signal) => {
                  const result = await post<string[]>("cluster/namespaces", {
                    context,
                  }, signal);
                  list(result);
                  if (!result.length) {
                    report("Список пуст. Введите имя вручную.");
                  }
                })}
            >
              Получить список
            </button>
          </div>
          {names.length > 0 && (
            <div className="namespaces">
              {names.map((n) => (
                <button
                  type="button"
                  key={n}
                  disabled={busy}
                  onClick={() => select(n)}
                >
                  {n}
                </button>
              ))}
            </div>
          )}
          <p>Имя можно ввести вручную без права на просмотр списка.</p>
          <button type="submit" disabled={busy || !namespace.trim()}>
            Загрузить снимок
          </button>
        </form>
      )}
      {busy && <p role="status">Загрузка…</p>}
      {error && <p role="alert" className="warning">{error}</p>}
      {!busy && !options.length && (
        <button type="button" onClick={contexts}>Повторить</button>
      )}
    </dialog>
  );
}

export function Policies(
  { source, close }: { source: Snapshot; close: () => void },
) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    ref.current?.showModal();
  }, []);
  return (
    <dialog ref={ref} onCancel={close} aria-labelledby="policies-title">
      <div className="row spread">
        <h2 id="policies-title">NetworkPolicy из кластера</h2>
        <button type="button" onClick={close}>Закрыть</button>
      </div>
      <p>{source.context} / {source.namespace} · Снимок в {source.time}</p>
      <ChoosePolicy policies={source.policies} />
      {source.policies.length
        ? <pre>{serialize(source.policies)}</pre>
        : <p>В этом пространстве имён нет NetworkPolicy.</p>}
    </dialog>
  );
}
