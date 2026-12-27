import type { IconKind } from "./roles.ts";

// Shared 24-unit grid for the canvas and inspector. The label next to the
// glyph carries its meaning for assistive technologies.
const marks = {
  client: (
    <>
      <circle cx="12" cy="7" r="4" />
      <path d="M4 21v-2a6 6 0 0 1 6-6h4a6 6 0 0 1 6 6v2Z" />
    </>
  ),
  frontend: (
    <>
      <path d="M2 3h20v18H2zM2 8h20M5 5.5h1m2 0h1" />
      <path d="M5 11h5v7H5z" fill="currentColor" stroke="none" />
      <path d="M12 12h7m-7 4h5" />
    </>
  ),
  api: <path d="m8 6-6 6 6 6m8-12 6 6-6 6M14 3l-4 18" strokeWidth="2" />,
  backend: (
    <>
      <path d="M2 3h20v7H2zM2 14h20v7H2zM5 6.5h2m2 0h2m-6 11h2m2 0h2" />
      <path d="M16 6.5h3m-3 11h3" strokeWidth="2.5" />
    </>
  ),
  database: (
    <>
      <ellipse cx="12" cy="5.5" rx="8.5" ry="3.5" />
      <path d="M3.5 5.5v13c0 4.7 17 4.7 17 0v-13M3.5 12c0 4.7 17 4.7 17 0" />
    </>
  ),
  gateway: <path d="M2 7h19m-5-5 5 5-5 5M22 17H3m5-5-5 5 5 5" />,
  cache: <path d="m13 2-9 12h7l-1 8 10-13h-8z" />,
  queue: <path d="M2 5h4v14H2zM10 5h4v14h-4zM18 5h4v14h-4z" />,
  workload: <path d="m12 2 9 5v10l-9 5-9-5V7zM3 7l9 5 9-5m-9 5v10" />,
};

export function RoleIcon({ kind }: { kind: IconKind }) {
  return (
    <svg className="roleIcon" aria-hidden="true" focusable="false"
      viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7">
      {marks[kind]}
    </svg>
  );
}
