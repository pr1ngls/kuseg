import type { Recognition } from "./discovery.ts";

export type IconKind =
  | "client" | "frontend" | "api" | "backend" | "database"
  | "gateway" | "queue" | "cache" | "workload";

// Keep uncertain titles (including "?") intact. A traffic destination alone
// does not identify a backend, nor does an outgoing request identify a UI.
export function roleIcon(info: Recognition): IconKind {
  if (info.profile?.status === "conflict") return "workload";
  switch (info.profile?.role) {
    case "Фронтенд":
      return "frontend";
    case "API":
      return "api";
    case "Бэкенд": case "Обработчик":
      return "backend";
    case "База данных": case "PostgreSQL": case "MySQL": case "MariaDB":
    case "MySQL / MariaDB": case "MongoDB":
      return "database";
    case "Шлюз": case "Прокси": case "Traefik":
      return "gateway";
    case "Кеш": case "Redis": case "Valkey":
      return "cache";
    case "Очередь": case "Kafka": case "RabbitMQ": case "NATS": case "AMQP":
      return "queue";
    default:
      return !info.profile?.role && info.activity === "Клиент" ? "client" : "workload";
  }
}
