import { ImportButton } from "./ImportButton.tsx";
import { recognize } from "./discovery.ts";
import { Traffic } from "./Traffic.tsx";
import { evidence, mergeTraffic, observedLinks, type TrafficReport } from "./traffic.ts";
import { Access, Comparison, Observations, useReach } from "./Reach.tsx";
import {
  allowedEdges,
  type Inventory,
  type Model,
  scenarios,
  status,
} from "./reach.ts";
import {
  type Candidate,
  Change,
  ChoosePolicy,
  Editor,
  type Policy,
  type Receipt,
} from "./Change.tsx";
import { Review, ReviewBar } from "./Review.tsx";
import { useEffect, useMemo, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import "@xyflow/react/dist/style.css";
import "./style.css";
import { Cluster, Policies, type Snapshot } from "./Cluster.tsx";
import { Canvas } from "./Canvas.tsx";
import { Inspector } from "./Inspector.tsx";
import {
  type Analysis,
  changeEdges,
  changes,
  key,
  type Link,
  post,
  type Project,
  title,
} from "./model.ts";
import { inventory, parseInput, serialize } from "./yaml.ts";

function Preview(
  { policies, close, project, initial, canWrite, model }: {
    policies: Policy[];
    model: Model;
    canWrite: boolean;
    close: () => void;
    project: Project;
    initial: Link[];
  },
) {
  const yaml = serialize(policies);
  const { added, removed } = changes(initial, project.edges);
  const names = new Map(project.nodes.map((n) => [n.id, title(n)]));
  const describe = (e: Link) =>
    names.get(e.from) + " → " + names.get(e.to) + " · " + e.port + "/" +
    e.protocol;
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    ref.current?.showModal();
  }, []);
  function download() {
    const url = URL.createObjectURL(
      new Blob([yaml], { type: "application/yaml" }),
    );
    const a = document.createElement("a");
    a.href = url;
    a.download = "kuseg-preview.yaml";
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  return (
    <dialog ref={ref} onCancel={close}>
      <div className="row spread">
        <h2>Черновик NetworkPolicy</h2>
        <button type="button" aria-label="Закрыть" onClick={close}>
          Закрыть
        </button>
      </div>
      <p className="warning">
        Правила изолируют выбранные поды в обоих направлениях. Доступ к DNS,
        внешним ресурсам и нераспознанным зависимостям может пропасть. Ниже
        смоделирован весь набор с заменой одноимённых политик. В кластер можно
        записать одну политику за раз. Проверьте селекторы и порты.
      </p>
      <details className="diff">
        <summary>
          Связи относительно импорта · добавлено {added.length} · удалено{" "}
          {removed.length}
        </summary>
        {added.map((e) => <div key={describe(e)}>+ {describe(e)}</div>)}
        {removed.map((e) => <div key={describe(e)}>− {describe(e)}</div>)}
      </details>
      <Comparison model={model} changes={policies} />
      <ChoosePolicy policies={policies} generated />
      <pre>{yaml}</pre>
      <div className="row spread">
        <small>
          {canWrite
            ? "Запись по одной политике с подтверждением"
            : "Применение в кластер отключено"}
        </small>
        <button type="button" onClick={download}>
          Скачать YAML
        </button>
      </div>
    </dialog>
  );
}

function App() {
  const [dialog, open] = useState<
    "cluster" | "policies" | "review" | "access" | "traffic"
  >();
  const [source, setSource] = useState<Snapshot>();
  const [project, setProject] = useState<Project>();
  const [file, setFile] = useState("");
  const [initial, baseline] = useState<Link[]>([]);
  const [local, setLocal] = useState<Inventory>();
  const model = useMemo<Model | undefined>(() => {
    const inv = source
      ? { snapshot: source.modelId, policies: source.policies }
      : local;
    return project && inv ? { ...inv, edges: project.edges } : undefined;
  }, [project, local, source]);
  const [traffic, setTraffic] = useState<TrafficReport>();
  const observations = useMemo(() => evidence(traffic), [traffic]);
  const recognition = useMemo(
    () => project && recognize(project, project.profiles, traffic),
    [project, traffic],
  );
  const extra = useMemo(() => observedLinks(project?.edges || [], traffic), [
    traffic,
    project,
  ]);
  const comparison = useMemo(
    () => model && scenarios(scenarios(model, initial), extra),
    [
      extra,
      model,
      initial,
    ],
  );
  const result = useReach(model);
  const verdicts = useMemo(
    () =>
      new Map(result.data?.rows.map((r) => [key(r.edge), status(r.before)])),
    [result.data],
  );
  const [history, remember] = useState<Link[][]>([]);
  const [selection, select] = useState("");
  const [draft, setDraft] = useState<Link>();
  const [analysis, setAnalysis] = useState<Analysis>();
  const [preview, setPreview] = useState<Policy[]>();
  const [candidate, edit] = useState<Candidate>();
  const [rollbacks, setRollbacks] = useState<
    {
      context: string;
      namespace: string;
      name: string;
      undo: string;
      expires: string;
    }[]
  >([]);
  function start(candidate: Candidate) {
    open(undefined);
    setPreview(undefined);
    edit(candidate);
  }
  function committed(name: string, result: Receipt) {
    if (!source) return;
    const { namespace, context } = source;
    const { version, spec, undo, expires } = result;
    const policies = source.policies.filter((p) => p.metadata.name !== name);
    if (version && spec) {
      policies.push({
        apiVersion: "networking.k8s.io/v1",
        kind: "NetworkPolicy",
        metadata: { name, namespace, resourceVersion: version },
        spec,
      });
    }
    setAnalysis(undefined);
    setSource({
      ...source,
      policies,
      notice: (undo ? "Сохранено" : "Откат выполнен") + " · " + name,
    });
    const others = rollbacks.filter((r) =>
      Date.parse(r.expires) > Date.now() &&
      (r.name !== name || r.namespace !== namespace || r.context !== context)
    );
    setRollbacks(
      undo && expires
        ? [{ name, namespace, context, undo, expires }, ...others]
        : others,
    );
    edit(undefined);
  }
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const revision = useRef(0);
  const run = async (task: () => Promise<void>) => {
    setError("");
    setBusy(true);
    try {
      await task();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  function pick(id: string) {
    select(id);
    setDraft(undefined);
    setAnalysis(undefined);
    setError("");
  }
  function replace(data: Project, name: string, snapshot?: Snapshot, sample?: TrafficReport) {
    revision.current++;
    setFile(name);
    setSource(snapshot);
    setTraffic(sample && mergeTraffic(undefined, sample));
    baseline(data.edges);
    setProject(data);
    remember([]);
    pick("");
    open(undefined);
  }
  async function load(upload: File) {
    if (
      history.length &&
      !globalThis.confirm("Заменить граф и сбросить историю правок?")
    ) return;
    await run(async () => {
      if (upload.size > 4 * 1024 * 1024) {
        throw new Error("Файл больше 4 МиБ.");
      }
      const docs = parseInput(await upload.text());
      const data = await post<Project>("import", docs);
      setLocal(inventory(docs));
      replace(data, upload.name);
    });
  }
  function connect(from: string, to: string) {
    if (!project) return;
    pick("");
    const source = from || project.nodes[0].id;
    setDraft({
      from: source,
      to: to || project.nodes.find((n) => n.id !== source)?.id || source,
      port: 80,
      protocol: "TCP",
      origin: "manual",
    });
  }
  function save(link?: Link) {
    if (!project) return;
    try {
      const edges = changeEdges(project.edges, selection, link);
      remember([...history.slice(-49), project.edges]);
      setProject({ ...project, edges });
      pick("");
    } catch (e) {
      setError((e as Error).message);
    }
  }
  function undo() {
    if (!project || !history.length) return;
    setProject({ ...project, edges: history[history.length - 1] });
    remember(history.slice(0, -1));
    pick("");
  }
  function addObserved(edge: Link) {
    if (!project || project.edges.some((e) => key(e) === key(edge))) return;
    if (project.edges.length >= 5000) {
      setError("Достигнут предел 5000 связей.");
      open(undefined);
      return;
    }
    remember([...history.slice(-49), project.edges]);
    setProject({ ...project, edges: changeEdges(project.edges, "", edge) });
    pick("");
  }
  function analyze(source = "", target = "", filtered = false) {
    void run(async () => {
      const report = result.data;
      if (filtered && !report) {
        throw new Error("Сначала дождитесь расчёта доступа.");
      }
      const next = await post<Analysis>("analyze", {
        nodes: project?.nodes,
        edges: filtered && project && report
          ? allowedEdges(project.edges, report)
          : project?.edges,
        source,
        target,
      });
      select("");
      setDraft(undefined);
      setAnalysis(
        filtered && analysis ? { ...analysis, path: next.path } : next,
      );
    });
  }
  const importButton = (
    <ImportButton busy={busy} onFile={load} onCluster={() => open("cluster")} />
  );
  return (
    <main aria-busy={busy}>
      <header>
        <h1>KuSeg</h1>
        {file && <code className="file" title={file}>{file}</code>}
        {project && (
          <div className="commands">
            {importButton}
            <button
              type="button"
              title="Отменить правку"
              aria-label="Отменить правку"
              disabled={!history.length || busy}
              onClick={undo}
            >
              Отменить
            </button>
            <button
              type="button"
              disabled={!project?.nodes.length || busy}
              aria-pressed={!!analysis}
              onClick={() => analysis ? pick("") : analyze()}
            >
              Анализ
            </button>

            <button
              type="button"
              disabled={!project?.nodes.length || busy}
              onClick={() =>
                run(async () =>
                  setPreview(await post<Policy[]>("preview", { nodes: project?.nodes, edges: project?.edges }))
                )}
            >
              Предпросмотр NetworkPolicy
            </button>
          </div>
        )}
      </header>
      {error && (
        <div role="alert" className="notice row spread">
          {error}
          <button
            type="button"
            onClick={() => setError("")}
            aria-label="Закрыть"
          >
            Закрыть
          </button>
        </div>
      )}
      {project
        ? (
          <div
            className={project.nodes.length
              ? "workspace"
              : "workspace emptyGraph"}
          >
            <section>
              {source && (
                <div className="snapshot row spread">
                  <span>
                    Снимок в {source.time} · {source.canWrite
                      ? "Запись с подтверждением"
                      : "Только чтение"}
                  </span>
                  <button type="button" onClick={() => open("traffic")}>
                    Трафик{traffic
                      ? " · связей " + observations.size +
                        (traffic.counters ? " · счётчиков " + traffic.counters.length : "")
                      : ""}
                  </button>
                  {source.notice && (
                    <span role="status">
                      {source.notice}. Обновите снимок для повторного анализа.
                    </span>
                  )}
                  {source.canWrite && rollbacks.filter((r) =>
                    r.namespace === source.namespace &&
                    r.context === source.context &&
                    Date.parse(r.expires) > Date.now()
                  ).map((r) => (
                    <button
                      type="button"
                      key={r.undo}
                      onClick={() =>
                        start({ undo: r.undo, name: r.name })}
                    >
                      Откатить {r.name} до{" "}
                      {new Date(r.expires).toLocaleTimeString("ru-RU")}
                    </button>
                  ))}
                  <button
                    type="button"
                    onClick={() => open("policies")}
                  >
                    Политики в кластере ({source.policies.length})
                  </button>
                </div>
              )}
              {source && !source.notice && (
                <ReviewBar
                  report={source.review}
                  blocked={source.blocked?.length}
                  show={() => open("review")}
                />
              )}
              {model && (
                <div className="row spread reachBar">
                  <span>
                    {result.error ? "Не удалось рассчитать доступ" : result.data
                      ? (
                        <>
                          <b>Доступ по связям</b> · разрешено{" "}
                          {Array.from(verdicts.values()).filter((v) =>
                            v === "Разрешено"
                          ).length} из {verdicts.size} · вне графа разрешено
                          {" "}
                          {result.data.other.before.allowed}
                          {result.data.truncated ? " (частично)" : ""}
                        </>
                      )
                      : "Расчёт доступа…"}
                  </span>
                  <button type="button" onClick={() => open("access")}>
                    Достижимость
                  </button>
                </div>
              )}
              {!!project.warnings.length && (
                <details className="warning">
                  <summary>
                    Замечания при импорте ({project.warnings.length})
                  </summary>
                  {project.warnings.map((w, i) => <div key={i}>{w}</div>)}
                </details>
              )}
              <div className="canvas">
                {project.nodes.length
                  ? (
                    <Canvas
                      key={revision.current}
                      graph={project}
                      recognition={recognition!}
                      verdicts={verdicts}
                      observations={observations}
                      extra={extra}
                      inspectTraffic={() => open("traffic")}
                      selection={selection}
                      analysis={analysis}
                      pick={pick}
                      connect={connect}
                    />
                  )
                  : (
                    <p className="empty">
                      {source?.review.pods.length
                        ? "Граф недоступен. Откройте замечания при импорте."
                        : "В этом пространстве имён нет поддерживаемых узлов."}
                    </p>
                  )}
              </div>
            </section>
            {project.nodes.length > 0 && (
              <Inspector
                recognition={recognition!}
                graph={project}
                selection={selection}
                draft={draft}
                analysis={analysis}
                analyzing={!!analysis}
                canFilter={!!result.data}
                analyze={analyze}
                save={save}
                connect={connect}
                pick={pick}
              />
            )}
          </div>
        )
        : (
          <section className="importStart">
            <h2>Граф сети</h2>
            <p aria-live="polite">
              {busy ? "Загрузка топологии…" : "Загрузите файл YAML или снимок кластера Kubernetes."}
            </p>
            {importButton}
          </section>
        )}
      {project && (
        <footer>
          <span>Узлы {project.nodes.length}</span>
          <span>Связи {project.edges.length}</span>
          <span>
            Пространства имён{" "}
            {new Set(project.nodes.map((n) => n.namespace)).size}
          </span>
          <span>{source ? "Снимок Kubernetes" : "Локальный режим"}</span>
        </footer>
      )}
      {dialog === "traffic" && source && model && project && (
        <Traffic
          source={source}
          model={model}
          graph={project}
          report={traffic}
          update={setTraffic}
          close={() => open(undefined)}
          add={addObserved}
        />
      )}
      <Observations.Provider value={observations}>
        {dialog === "access" && model && project && comparison && (
          <Access
            model={model}
            comparison={comparison}
            replicas={source?.review.pods.map((p) =>
              source.namespace + "/Pod/" + p.name
            )}
            nodes={project.nodes}
            result={result}
            close={() => open(undefined)}
          />
        )}
        {dialog === "cluster" && (
          <Cluster
            previous={source}
            modified={history.length > 0}
            close={() => open(undefined)}
            load={(data, snapshot, sample) =>
              replace(
                data,
                snapshot.context + " / " + snapshot.namespace,
                snapshot,
                sample,
              )}
          />
        )}
        <Editor.Provider value={source?.canWrite ? start : undefined}>
          {dialog === "review" && source && project && model && (
            <Review
              source={source}
              model={model}
              graph={project}
              traffic={traffic}
              add={addObserved}
              showTraffic={() => open("traffic")}
              close={() => open(undefined)}
            />
          )}
          {dialog === "policies" && source && (
            <Policies
              source={source}
              close={() => open(undefined)}
            />
          )}
          {busy && <div className="busy" />}
          {preview && project && comparison && (
            <Preview
              initial={initial}
              model={comparison}
              project={project}
              policies={preview}
              canWrite={!!source?.canWrite}
              close={() => setPreview(undefined)}
            />
          )}
        </Editor.Provider>
        {source && candidate && comparison && (
          <Change
            source={source}
            candidate={candidate}
            model={comparison}
            close={() => edit(undefined)}
            done={committed}
          />
        )}
      </Observations.Provider>
    </main>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
