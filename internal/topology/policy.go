package topology

import (
	"crypto/sha256"
	"fmt"
	"sort"
)

type object = map[string]any

// Preview produces a complete, restrictive draft. Never turn a community
// into an allow-all rule. Only explicit edges authorize a connection.
func (g Graph) Preview() ([]object, error) {
	if err := g.Validate(); err != nil {
		return nil, err
	}
	nodes := append([]Node(nil), g.Nodes...)
	edges := append([]Edge(nil), g.Edges...)
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
	sort.Slice(edges, func(i, j int) bool {
		a, b := edges[i], edges[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		if a.Protocol != b.Protocol {
			return a.Protocol < b.Protocol
		}
		return a.Port < b.Port
	})
	index := map[string]Node{}
	for _, n := range nodes {
		if len(n.Labels) == 0 {
			return nil, fmt.Errorf("%s: у подов нет меток", n.ID)
		}
		for _, o := range nodes {
			if n.Namespace == o.Namespace && n.ID != o.ID && matches(o.Labels, n.Labels) {
				return nil, fmt.Errorf("селектор %s также выбирает %s", n.ID, o.ID)
			}
		}
		index[n.ID] = n
	}
	policies := make([]object, 0, len(nodes))
	for _, node := range nodes {
		policies = append(policies, buildPolicy(node, index, edges, ""))
	}
	return policies, nil
}

// DirectionalDraft restricts one direction only. The caller must first check
// live selectors and confirm that all matching replicas lack isolation.
func (g Graph) DirectionalDraft(id, direction string) map[string]any {
	if direction != "ingress" && direction != "egress" {
		return nil
	}
	index := map[string]Node{}
	for _, n := range g.Nodes {
		index[n.ID] = n
	}
	node, ok := index[id]
	if !ok {
		return nil
	}
	return buildPolicy(node, index, g.Edges, direction)
}

func buildPolicy(node Node, index map[string]Node, edges []Edge, only string) object {
	spec := object{
		"podSelector": object{"matchLabels": node.Labels},
		"policyTypes": []string{"Ingress", "Egress"},
	}
	for _, e := range edges {
		add := func(direction, key, id string) {
			peer := index[id]
			selector := object{"podSelector": object{"matchLabels": peer.Labels}}
			if peer.Namespace != node.Namespace {
				selector["namespaceSelector"] = object{"matchLabels": object{"kubernetes.io/metadata.name": peer.Namespace}}
			}
			rules, _ := spec[direction].([]object)
			spec[direction] = append(rules, object{key: []object{selector}, "ports": []object{{"protocol": e.Protocol, "port": e.Port}}})
		}
		if e.From == node.ID && only != "ingress" {
			add("egress", "to", e.To)
		}
		if e.To == node.ID && only != "egress" {
			add("ingress", "from", e.From)
		}
	}
	name := fmt.Sprintf("kuseg-%x", sha256.Sum256([]byte(node.ID)))[:22]
	if only != "" {
		if spec[only] == nil {
			return nil
		}
		if only == "ingress" {
			spec["policyTypes"] = []string{"Ingress"}
		} else {
			spec["policyTypes"] = []string{"Egress"}
		}
		name += "-draft-" + only
	}
	return object{
		"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy",
		"metadata": object{"name": name, "namespace": node.Namespace, "labels": object{"app.kubernetes.io/managed-by": "kuseg"}},
		"spec":     spec,
	}
}
