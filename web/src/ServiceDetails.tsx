import type { Recognition } from "./discovery.ts";

export function ServiceDetails({ info }: { info: Recognition }) {
  const { profile, activity } = info;
  return (
    <div className="serviceDetails">
      <h3>Распознавание сервиса</h3>
      {profile?.status === "conflict"
        ? <p>Признаки расходятся. Проверьте контейнеры этого узла.</p>
        : profile?.role
        ? <p>{profile.status === "likely" ? "Возможно, " : "По конфигурации — "}<b>{profile.role}</b></p>
        : <p>Тип приложения неизвестен.</p>}
      {profile?.evidence?.map((e) => <div key={e}>{e}</div>)}
      {activity && <p>По трафику — <b>{activity}</b></p>}
      {!!profile?.services?.length && (
        <>
          <h3>Service по меткам</h3>
          <table>
            <thead><tr><th>Имя</th><th>Service → под</th></tr></thead>
            <tbody>
              {profile.services.map((s, i) => (
                <tr key={i}>
                  <td>{s.name}</td>
                  <td>{s.port} → {s.target ?? "?"}/{s.protocol}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {profile.truncated && <small>Показаны первые 32 порта.</small>}
        </>
      )}
    </div>
  );
}
