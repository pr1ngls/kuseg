// Package topology models intended connections between workload groups.
// A directed edge represents initiation of traffic to a destination pod port.
package topology

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

type Node struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Namespace string            `json:"namespace"`
	Kind      string            `json:"kind"`
	Labels    map[string]string `json:"labels"`
}
type Edge struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Origin   string `json:"origin"`
}
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}
type ImportResult struct {
	Graph
	Profiles map[string]Profile `json:"profiles,omitempty"`
	Warnings []string           `json:"warnings"`
}

var dns = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
var label = regexp.MustCompile(`^[a-zA-Z0-9]([-a-zA-Z0-9_.]*[a-zA-Z0-9])?$`)

func validDNS(name string) bool {
	if len(name) > 253 {
		return false
	}
	for _, part := range strings.Split(name, ".") {
		if len(part) > 63 || !dns.MatchString(part) {
			return false
		}
	}
	return true
}
func validLabel(s string) bool { return len(s) <= 63 && label.MatchString(s) }
func validKey(key string) bool {
	prefix, name, ok := strings.Cut(key, "/")
	if !ok {
		return validLabel(key)
	}
	return validDNS(prefix) && validLabel(name)
}
func matches(labels, selector map[string]string) bool {
	if len(selector) == 0 {
		return false
	}
	for k, v := range selector {
		if l, ok := labels[k]; !ok || l != v {
			return false
		}
	}
	return true
}
func (g Graph) Validate() error {
	if len(g.Nodes) == 0 || len(g.Nodes) > 500 || len(g.Edges) > 5000 {
		return fmt.Errorf("допустимо 1–500 узлов и до 5000 связей")
	}
	ids := map[string]bool{}
	for _, n := range g.Nodes {
		if !validDNS(n.Name) || len(n.Namespace) > 63 || !dns.MatchString(n.Namespace) || !isWorkload(n.Kind) || n.ID != n.Namespace+"/"+n.Kind+"/"+n.Name || ids[n.ID] {
			return fmt.Errorf("некорректный или повторный ресурс %q", n.ID)
		}
		ids[n.ID] = true
		for k, v := range n.Labels {
			if !validKey(k) || (v != "" && !validLabel(v)) {
				return fmt.Errorf("некорректная метка %q у %s", k, n.ID)
			}
		}
	}
	seen := map[Edge]bool{}
	for _, e := range g.Edges {
		if !ids[e.From] || !ids[e.To] || e.Port < 1 || e.Port > 65535 || (e.Protocol != "TCP" && e.Protocol != "UDP" && e.Protocol != "SCTP") {
			return fmt.Errorf("проверьте узлы, порт и протокол связи %s → %s", e.From, e.To)
		}
		e.Origin = ""
		if seen[e] {
			return fmt.Errorf("связь уже существует")
		}
		seen[e] = true
	}
	return nil
}

// Path uses BFS on dependency edges. It does not imply packet forwarding.
func (g Graph) Path(from, to string) []string {
	adj := map[string][]string{}
	for _, n := range g.Nodes {
		adj[n.ID] = nil
	}
	if _, ok := adj[from]; !ok {
		return nil
	}
	for _, e := range g.Edges {
		adj[e.From] = append(adj[e.From], e.To)
	}
	prev := map[string]string{from: ""}
	queue := []string{from}
	for i := 0; i < len(queue); i++ {
		v := queue[i]
		if v == to {
			var path []string
			for ; v != ""; v = prev[v] {
				path = append(path, v)
			}
			for l, r := 0, len(path)-1; l < r; l, r = l+1, r-1 {
				path[l], path[r] = path[r], path[l]
			}
			return path
		}
		sort.Strings(adj[v])
		for _, w := range adj[v] {
			if _, ok := prev[w]; !ok {
				prev[w] = v
				queue = append(queue, w)
			}
		}
	}
	return []string{}
}
