package topology

import "sort"

// Segments runs Louvain with resolution 1. Each directed port/protocol
// contributes unit weight to the undirected projection. Store twice the
// weight of a self-loop on the diagonal, including after contraction.
func (g Graph) Segments() map[string]int {
	ids := make([]string, 0, len(g.Nodes))
	for _, node := range g.Nodes {
		ids = append(ids, node.ID)
	}
	sort.Strings(ids)
	groups := map[string]int{}
	weights := matrix(len(ids))
	for i, id := range ids {
		groups[id] = i
	}
	for _, edge := range g.Edges {
		a, b := groups[edge.From], groups[edge.To]
		weights[a][b]++
		weights[b][a]++
	}
	for len(weights) > 1 {
		part, count := partition(weights)
		if count == len(weights) {
			break
		}
		for id, old := range groups {
			groups[id] = part[old]
		}
		next := matrix(count)
		for i, row := range weights {
			for j, w := range row {
				next[part[i]][part[j]] += w
			}
		}
		weights = next
	}
	for id := range groups {
		groups[id]++
	}
	return groups
}
func matrix(n int) [][]int64 {
	a := make([][]int64, n)
	for i := range a {
		a[i] = make([]int64, n)
	}
	return a
}
func partition(a [][]int64) ([]int, int) {
	n := len(a)
	part := make([]int, n)
	degree := make([]int64, n)
	var total int64
	for i, row := range a {
		part[i] = i
		for _, w := range row {
			degree[i] += w
		}
		total += degree[i]
	}
	sums := append([]int64(nil), degree...)
	links := make([]int64, n)
	for {
		moved := false
		for i, row := range a {
			clear(links)
			for j, w := range row {
				if i != j {
					links[part[j]] += w
				}
			}
			old := part[i]
			sums[old] -= degree[i]
			// Compare changes in modularity in integer units. Strict improvement
			// and stable vertex order avoid cycles and random tie-breaking.
			score := func(c int) int64 { return total*links[c] - degree[i]*sums[c] }
			best := old
			for c, w := range links {
				if w > 0 && score(c) > score(best) {
					best = c
				}
			}
			sums[best] += degree[i]
			if best != old {
				part[i] = best
				moved = true
			}
		}
		if !moved {
			break
		}
	}
	compact := map[int]int{}
	for i, c := range part {
		if _, ok := compact[c]; !ok {
			compact[c] = len(compact)
		}
		part[i] = compact[c]
	}
	return part, len(compact)
}
