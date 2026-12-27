package topology

import (
	"fmt"
	"sort"
	"strings"
)

// Profile describes a workload, never a permission or a trust level.
// Services are selector matches against the imported pod template, not endpoints.
type Profile struct {
	Role      string    `json:"role,omitempty"`
	Status    string    `json:"status"`
	Evidence  []string  `json:"evidence,omitempty"`
	Services  []Binding `json:"services,omitempty"`
	Truncated bool      `json:"truncated,omitempty"`
}

type Binding struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Port     int    `json:"port"`
	Target   int    `json:"target,omitempty"`
}

// Only exact names count. A postgres-exporter or redis-client is not a database.
var products = map[string]string{
	"postgres": "PostgreSQL", "postgresql": "PostgreSQL", "mysql": "MySQL",
	"mariadb": "MariaDB", "redis": "Redis", "valkey": "Valkey", "mongo": "MongoDB",
	"mongodb": "MongoDB", "nginx": "NGINX", "rabbitmq": "RabbitMQ", "nats": "NATS",
	"kafka": "Kafka", "prometheus": "Prometheus", "grafana": "Grafana",
	"elasticsearch": "Elasticsearch", "coredns": "CoreDNS", "traefik": "Traefik",
}
var components = map[string]string{
	"api": "API", "backend": "Бэкенд", "frontend": "Фронтенд", "gateway": "Шлюз",
	"database": "База данных", "cache": "Кеш", "worker": "Обработчик",
	"monitoring": "Мониторинг", "queue": "Очередь", "proxy": "Прокси",
}
var tcpHints = map[int]string{
	5432: "PostgreSQL", 6379: "Redis", 3306: "MySQL / MariaDB", 27017: "MongoDB",
	5672: "AMQP", 4222: "NATS", 9092: "Kafka",
}

func protocol(value string) string {
	if value == "" {
		return "TCP"
	}
	return value
}

func imageBase(image string) string {
	ref, _, _ := strings.Cut(image, "@")
	base, _, _ := strings.Cut(ref[strings.LastIndexByte(ref, '/')+1:], ":")
	return strings.ToLower(base)
}

type hints map[string]map[string]bool

func (h hints) add(role, source string) {
	if role == "" {
		return
	}
	if h[role] == nil {
		h[role] = map[string]bool{}
	}
	h[role][source] = true
}

// Prefer software identity, then declared function, then weak port hints.
// Multiple candidates at the winning level are intentionally left unresolved.
func (p *Profile) classify(levels ...hints) {
	p.Status = "unknown"
	for i, level := range levels {
		if len(level) == 0 {
			continue
		}
		for role, sources := range level {
			if len(level) > 1 {
				p.Status = "conflict"
			} else {
				p.Role, p.Status = role, "likely"
				if i < 2 && len(sources) >= 2 {
					p.Status = "supported"
				}
			}
			for source := range sources {
				p.Evidence = append(p.Evidence, source+" → "+role)
			}
		}
		sort.Strings(p.Evidence)
		return
	}
}

func discover(nodes []Node, pods map[string]podSpec, services map[string]service) map[string]Profile {
	keys := make([]string, 0, len(services))
	for key := range services {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	profiles := make(map[string]Profile, len(nodes))
	for _, n := range nodes {
		var profile Profile
		identity, role, ports := hints{}, hints{}, hints{}
		pod := pods[n.ID]
		for _, c := range pod.Containers {
			identity.add(products[imageBase(c.Image)], "Образ")
			for _, port := range c.Ports {
				if protocol(port.Protocol) == "TCP" {
					ports.add(tcpHints[port.ContainerPort], fmt.Sprintf("TCP %d", port.ContainerPort))
				}
			}
		}
		// Different label keys often duplicate one another. Count them once.
		for _, k := range []string{"app.kubernetes.io/name", "app.kubernetes.io/component", "app", "component", "tier"} {
			v := strings.ToLower(n.Labels[k])
			identity.add(products[v], "Метка")
			role.add(components[v], "Метка")
		}
		identity.add(products[n.Name], "Имя ресурса")
		role.add(components[n.Name], "Имя ресурса")
		for _, key := range keys {
			name, ns, _ := strings.Cut(key, ".")
			svc := services[key]
			if ns != n.Namespace || !matches(n.Labels, svc.Selector) {
				continue
			}
			identity.add(products[name], "Имя Service")
			role.add(components[name], "Имя Service")
			for _, port := range svc.Ports {
				target, proto := resolvePort(port, pod), protocol(port.Protocol)
				if target < 1 || target > 65535 {
					target = 0
				}
				if proto == "TCP" {
					ports.add(tcpHints[target], fmt.Sprintf("TCP %d", target))
				}
				if len(profile.Services) < 32 {
					profile.Services = append(profile.Services, Binding{name, proto, port.Port, target})
				} else {
					profile.Truncated = true
				}
			}
		}
		profile.classify(identity, role, ports)
		profiles[n.ID] = profile
	}
	return profiles
}
