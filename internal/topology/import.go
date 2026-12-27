package topology

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

type metadata struct {
	Name      string
	Namespace string
	Labels    map[string]string
}
type podSpec struct {
	HostNetwork bool
	Containers  []struct {
		Image string
		Env   []struct{ Name, Value string }
		Ports []struct {
			Name, Protocol string
			ContainerPort  int
		}
	}
}
type servicePort struct {
	Port       int
	Protocol   string
	TargetPort json.RawMessage
}
type resource struct {
	Kind     string
	Metadata metadata
	Spec     json.RawMessage
}
type service struct {
	Selector map[string]string
	Ports    []servicePort
}

func isWorkload(kind string) bool {
	switch kind {
	case "Pod", "Deployment", "StatefulSet", "DaemonSet", "Job", "ReplicaSet":
		return true
	}
	return false
}

// Import accepts JSON versions of YAML documents. Only literal service URLs
// provide evidence of dependencies. A Service selector alone is insufficient.
func Import(documents []json.RawMessage) (ImportResult, error) {
	result := ImportResult{Graph: Graph{Nodes: []Node{}, Edges: []Edge{}}, Warnings: []string{}}
	warn := func(msg string) {
		if len(result.Warnings) < 50 {
			result.Warnings = append(result.Warnings, msg)
		}
	}
	pods := map[string]podSpec{}
	services := map[string]service{}
	for i, doc := range documents {
		var r resource
		if json.Unmarshal(doc, &r) != nil || r.Kind == "" {
			return result, fmt.Errorf("ресурс %d без корректного kind или metadata", i+1)
		}
		m := r.Metadata
		if m.Namespace == "" {
			m.Namespace = "default"
		}
		id := m.Namespace + "/" + r.Kind + "/" + m.Name
		switch {
		case isWorkload(r.Kind):
			var spec podSpec
			if r.Kind == "Pod" {
				if err := json.Unmarshal(r.Spec, &spec); err != nil {
					return result, fmt.Errorf("%s: проверьте spec", id)
				}
			} else {
				var s struct {
					Template struct {
						Metadata metadata
						Spec     podSpec
					}
				}
				if err := json.Unmarshal(r.Spec, &s); err != nil {
					return result, fmt.Errorf("%s: проверьте spec.template", id)
				}
				m.Labels = s.Template.Metadata.Labels
				spec = s.Template.Spec
			}
			if len(spec.Containers) == 0 || spec.HostNetwork {
				return result, fmt.Errorf("%s: нужны containers без hostNetwork", id)
			}
			result.Nodes = append(result.Nodes, Node{id, m.Name, m.Namespace, r.Kind, m.Labels})
			pods[id] = spec
		case r.Kind == "Service":
			var s service
			key := m.Name + "." + m.Namespace
			if _, exists := services[key]; exists || !dns.MatchString(m.Name) || json.Unmarshal(r.Spec, &s) != nil {
				return result, fmt.Errorf("некорректный или повторный %s", id)
			}
			services[key] = s
		case r.Kind == "NetworkPolicy":
			warn(id + ": существующая политика не учитывается в проекте правил")
		default:
			warn("Пропущен ресурс типа " + r.Kind)
		}
	}
	if err := result.Validate(); err != nil {
		return result, err
	}
	sort.Slice(result.Nodes, func(i, j int) bool { return result.Nodes[i].ID < result.Nodes[j].ID })
	result.Profiles = discover(result.Nodes, pods, services)
	seen := map[Edge]bool{}
	for _, src := range result.Nodes {
		for _, c := range pods[src.ID].Containers {
			for _, env := range c.Env {
				host, ns, port := endpoint(env.Value, src.Namespace)
				svc, found := services[host+"."+ns]
				if !found {
					continue
				}
				resolved := false
				for _, p := range svc.Ports {
					if p.Port != port || (p.Protocol != "" && p.Protocol != "TCP") {
						continue
					}
					for _, dst := range result.Nodes {
						if dst.Namespace != ns || !matches(dst.Labels, svc.Selector) {
							continue
						}
						target := resolvePort(p, pods[dst.ID])
						if target == 0 {
							continue
						}
						resolved = true
						edge := Edge{src.ID, dst.ID, target, "TCP", "config"}
						if !seen[edge] {
							result.Edges = append(result.Edges, edge)
							seen[edge] = true
						}
					}
				}
				if !resolved {
					warn(src.ID + ": не удалось определить порт или получателя для " + env.Name)
				}
			}
		}
	}
	return result, result.Validate()
}

func endpoint(value, namespace string) (string, string, int) {
	if !strings.Contains(value, "://") {
		value = "tcp://" + value
	}
	u, err := url.Parse(value)
	if err != nil {
		return "", "", 0
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	host = strings.TrimSuffix(strings.TrimSuffix(host, ".svc.cluster.local"), ".svc")
	parts := strings.Split(host, ".")
	if len(parts) > 2 {
		return "", "", 0
	}
	if len(parts) == 2 {
		namespace = parts[1]
	}
	port, _ := strconv.Atoi(u.Port())
	if u.Port() == "" {
		switch u.Scheme {
		case "http":
			port = 80
		case "https":
			port = 443
		}
	}
	if port < 1 || port > 65535 {
		return "", "", 0
	}
	return parts[0], namespace, port
}
func resolvePort(p servicePort, pod podSpec) int {
	if len(p.TargetPort) == 0 {
		return p.Port
	}
	var n int
	if json.Unmarshal(p.TargetPort, &n) == nil {
		return n
	}
	var name string
	if json.Unmarshal(p.TargetPort, &name) != nil || name == "" {
		return 0
	}
	for _, c := range pod.Containers {
		for _, target := range c.Ports {
			if target.Name == name && protocol(target.Protocol) == protocol(p.Protocol) {
				return target.ContainerPort
			}
		}
	}
	return 0
}
