import { useRef } from "react";

type Props = {
  busy: boolean;
  onFile: (file: File) => void;
  onCluster: () => void;
};

export function ImportButton({ busy, onFile, onCluster }: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLInputElement>(null);
  function choose(action: () => void) {
    dialog.current?.close();
    action();
  }
  return (
    <>
      <button type="button" className="importButton" disabled={busy}
        aria-haspopup="dialog" onClick={() => dialog.current?.showModal()}>
        Импорт
      </button>
      <input ref={input} hidden type="file" accept=".yaml,.yml,.json"
        onChange={(event) => {
          const file = event.target.files?.[0];
          event.target.value = "";
          if (file) onFile(file);
        }}
      />
      <dialog className="importDialog" ref={dialog} aria-labelledby="import-title">
        <h2 id="import-title">Источник данных</h2>
        <button type="button" className="importOption" aria-label="Файл YAML"
          onClick={() => choose(() => input.current?.click())}>
          <b>Файл YAML</b>
          <span>Выбрать файл .yaml, .yml или .json на компьютере</span>
        </button>
        <button type="button" className="importOption" aria-label="Kubernetes"
          onClick={() => choose(onCluster)}>
          <b>Kubernetes</b>
          <span>Выбрать кластер и пространство имён для снимка</span>
        </button>
        <button type="button" onClick={() => dialog.current?.close()}>Отмена</button>
      </dialog>
    </>
  );
}
