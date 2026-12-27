package review

import (
	"k8s.io/apimachinery/pkg/labels"
	"kuseg/internal/topology"
)

// Refuse to infer blanket denial from missing dependencies. A suggested
// direction must have evidence and all peers must have unambiguous labels.
func (r *Report) propose(graph topology.Graph, covered map[string][]bool) {
	if len(graph.Nodes) == 0 || len(graph.Edges) == 0 {
		return
	}
	gaps := map[string]*Finding{}
	for i := range r.Findings {
		f := &r.Findings[i]
		if f.Policy == "" {
			gaps[f.Direction] = f
		}
	}
	if len(gaps) == 0 {
		return
	}
	groups := map[string][]int{}
	for i, p := range r.Pods {
		groups[p.Node] = append(groups[p.Node], i)
	}
	usable := map[string]bool{}
	for _, node := range graph.Nodes {
		if len(node.Labels) == 0 || len(groups[node.ID]) == 0 {
			continue
		}
		selector := labels.Set(node.Labels).AsSelector()
		ok := true
		for _, other := range graph.Nodes {
			if other.ID != node.ID && selector.Matches(labels.Set(other.Labels)) {
				ok = false
				break
			}
		}
		for _, p := range r.Pods {
			if selector.Matches(p.Labels) != (p.Node == node.ID) {
				ok = false
				break
			}
		}
		usable[node.ID] = ok
	}
	for direction, f := range gaps {
		blocked := map[string]bool{}
		for _, edge := range graph.Edges {
			subject, peer := edge.From, edge.To
			if direction == ingress {
				subject, peer = peer, subject
			}
			if !usable[peer] {
				blocked[subject] = true
			}
		}
		for _, node := range graph.Nodes {
			id := node.ID
			if !usable[id] || blocked[id] {
				continue
			}
			isolated := false
			for _, i := range groups[id] {
				if covered[direction][i] {
					isolated = true
					break
				}
			}
			if isolated {
				continue
			}
			if policy := graph.DirectionalDraft(id, direction); policy != nil {
				f.Drafts = append(f.Drafts, Draft{Node: id, Policy: policy})
			}
		}
	}
}
