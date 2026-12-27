import { parseAllDocuments, stringify } from "yaml";

// Keep secrets, image credentials, commands and unrelated configuration out of the API.
function imageName(value: unknown) {
  if (typeof value !== "string") return;
  const name = value.split("@", 1)[0].split("/").at(-1)?.split(":")[0];
  return name && /^[a-z0-9][a-z0-9._-]{0,127}$/.test(name) ? name : undefined;
}

function extract(resource: any): unknown[] {
  if (
    !resource || typeof resource !== "object" ||
    typeof resource.kind !== "string"
  ) throw new Error("Укажите kind в каждом документе.");
  const { kind, metadata, spec } = resource;
  if (kind === "List") return resource.items.flatMap(extract);
  const meta = { name: metadata?.name, namespace: metadata?.namespace };
  if (kind === "NetworkPolicy") {
    if (
      Object.keys(spec || {}).some((k) =>
        !["podSelector", "policyTypes", "ingress", "egress"].includes(k)
      )
    ) {
      throw new Error("Неизвестное поле spec в NetworkPolicy.");
    }
    if (!metadata?.name || !spec?.podSelector) {
      throw new Error("Проверьте имя и podSelector NetworkPolicy.");
    }
    return [{
      kind,
      metadata: meta,
      spec: {
        podSelector: spec.podSelector,
        policyTypes: spec.policyTypes,
        ingress: spec.ingress,
        egress: spec.egress,
      },
    }];
  }
  if (kind === "Service") {
    return [{
      kind,
      metadata: meta,
      spec: { selector: spec?.selector, ports: spec?.ports },
    }];
  }
  if (
    !["Pod", "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job"]
      .includes(kind)
  ) return [{ kind, metadata: meta }];
  const pod = kind === "Pod" ? resource : spec?.template;
  const podSpec = {
    hostNetwork: pod?.spec?.hostNetwork,
    containers: pod?.spec?.containers?.map((c: any) => ({
      image: imageName(c.image),
      ports: c.ports,
      env: c.env?.flatMap(({ name, value }: any) => {
        if (typeof value !== "string") return [];
        // Send only endpoint candidates, stripping userinfo, paths and queries.
        const match =
          /^(?:([a-zA-Z][\w+.-]*):\/\/)?(?:[^/?#\s]*@)?([\w.-]+)(:\d+)?(?:[/?#].*)?$/
            .exec(value);
        if (!match || (!match[1] && !match[3])) return [];
        return [{
          name,
          value: (match[1] ? match[1] + "://" : "") + match[2] +
            (match[3] || ""),
        }];
      }),
    })),
  };
  const labels = pod?.metadata?.labels;
  return [
    kind === "Pod" ? { kind, metadata: { ...meta, labels }, spec: podSpec } : {
      kind,
      metadata: meta,
      spec: { template: { metadata: { labels }, spec: podSpec } },
    },
  ];
}

export function parseInput(text: string) {
  if (new TextEncoder().encode(text).length > 4 * 1024 * 1024) {
    throw new Error("Файл больше 4 МиБ.");
  }
  const docs = parseAllDocuments(text, { prettyErrors: false });
  const result = docs.flatMap((d) => {
    if (d.errors.length) throw new Error("Ошибка YAML. " + d.errors[0].message);
    if (d.contents === null) return [];
    return extract(d.toJS({ maxAliasCount: 0 }));
  });
  if (!result.length) throw new Error("YAML не содержит ресурсов.");
  return result;
}
export function serialize(policies: unknown[]) {
  return policies.map((p) =>
    stringify(p, {
      lineWidth: 0,
      defaultStringType: "QUOTE_DOUBLE",
      defaultKeyType: "PLAIN",
    })
  ).join("---\n");
}

// A local controller represents one template pod. Never copy env or full pod
// specs into a simulation request, even for YAML imported through a List.
export function inventory(documents: unknown[]) {
  const pods = [], policies = [];
  for (const raw of documents) {
    const { kind, metadata, spec } = raw as any;
    const namespace = metadata.namespace || "default";
    const name = metadata.name;
    if (kind === "NetworkPolicy") {
      policies.push({ metadata: { name, namespace }, spec });
      continue;
    }
    const pod = kind === "Pod" ? raw as any : spec?.template;
    if (!pod) continue;
    const ports = pod.spec.containers.flatMap((c: any) =>
      (c.ports || []).map((p: any) => ({
        name: p.name,
        protocol: p.protocol || "TCP",
        containerPort: p.containerPort,
      }))
    );
    pods.push({
      node: namespace + "/" + kind + "/" + name,
      name,
      labels: pod.metadata.labels,
      ports,
    });
  }
  return { pods, policies };
}
