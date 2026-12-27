package reach

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"kuseg/internal/topology"
)

// A ring of 100 services with five replicas each. Each service needs only
// the next service on TCP/8080. Evaluate all known ports, excluding self.
func ring500(t testing.TB) Query {
	t.Helper()
	var g topology.Graph
	var q Query
	id := func(i int) string { return fmt.Sprintf("sample/Deployment/app-%d", i) }
	for i := 0; i < 100; i++ {
		name := fmt.Sprintf("app-%d", i)
		labels := map[string]string{"app": name}
		g.Nodes = append(g.Nodes, topology.Node{ID: id(i), Namespace: "sample", Kind: "Deployment", Name: name, Labels: labels})
		g.Edges = append(g.Edges, topology.Edge{From: id(i), To: id((i + 1) % 100), Port: 8080, Protocol: "TCP"})
		for replica := 0; replica < 5; replica++ {
			q.Pods = append(q.Pods, Pod{Node: id(i), Name: fmt.Sprintf("%s-%d", name, replica), Labels: labels, Ports: []Port{{"http", "TCP", 8080}}})
		}
	}
	q.Edges = g.Edges
	preview, err := g.Preview()
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(preview)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &q.Changes); err != nil {
		t.Fatal(err)
	}
	return q
}
func TestRing500(t *testing.T) {
	r := evaluate(t, ring500(t))
	const dependencies = 100 * 5 * 5
	const outside = 500*499 - dependencies
	t.Logf("dependencies %+v, outside %+v", r.Dependencies, r.Other)
	if r.Truncated || r.Missing != 0 || r.Dependencies.Before.Allowed != dependencies || r.Dependencies.After.Allowed != dependencies || r.Other.Lost != outside || r.Other.After.Allowed != 0 {
		t.Fatal("unexpected access matrix")
	}
}
func BenchmarkRing500(b *testing.B) {
	q := ring500(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Evaluate(context.Background(), q); err != nil {
			b.Fatal(err)
		}
	}
}
