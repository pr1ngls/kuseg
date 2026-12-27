package topology

import (
	"encoding/json"
	"reflect"
	"testing"
)

func node(name, ns string) Node {
	return Node{ns + "/Pod/" + name, name, ns, "Pod", map[string]string{"app": name}}
}
func edge(a, b Node) Edge { return Edge{a.ID, b.ID, 80, "TCP", "manual"} }

func TestImport(t *testing.T) {
	raw := []json.RawMessage{
		[]byte(`{"kind":"Deployment","metadata":{"name":"web"},"spec":{"template":{"metadata":{"labels":{"app":"web"}},"spec":{"containers":[{"env":[{"value":"http://api.dev.svc.cluster.local"},{"value":"api.dev:80"}]}]}}}}`),
		[]byte(`{"kind":"Pod","metadata":{"name":"backend","namespace":"dev","labels":{"app":"api"}},"spec":{"containers":[{"ports":[{"name":"web","containerPort":8888}]}]}}`),
		[]byte(`{"kind":"Service","metadata":{"name":"api","namespace":"dev"},"spec":{"selector":{"app":"api"},"ports":[{"port":80,"targetPort":"web"}]}}`),
	}
	r, err := Import(raw)
	want := []Edge{{"default/Deployment/web", "dev/Pod/backend", 8888, "TCP", "config"}}
	if err != nil || !reflect.DeepEqual(r.Edges, want) {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = Import(raw[1:])
	if err != nil || len(r.Edges) != 0 {
		t.Fatal("unreferenced Service creates no edges")
	}
}

func TestPreview(t *testing.T) {
	a, b, c := node("a", "default"), node("b", "data"), node("c", "default")
	g := Graph{[]Node{a, b, c}, []Edge{edge(a, b)}}
	ps, err := g.Preview()
	if err != nil || len(ps) != 3 {
		t.Fatal(err)
	}
	specs := map[string]object{}
	for _, p := range ps {
		spec := p["spec"].(object)
		name := spec["podSelector"].(object)["matchLabels"].(map[string]string)["app"]
		specs[name] = spec
		if len(spec["policyTypes"].([]string)) != 2 {
			t.Fatal("missing isolation")
		}
	}
	if specs["a"]["ingress"] != nil || specs["b"]["egress"] != nil || specs["c"]["ingress"] != nil || specs["c"]["egress"] != nil {
		t.Fatal("unexpected permission")
	}
	rule := specs["a"]["egress"].([]object)[0]
	peer := rule["to"].([]object)[0]
	if peer["namespaceSelector"].(object)["matchLabels"].(object)["kubernetes.io/metadata.name"] != "data" || peer["podSelector"] == nil || rule["ports"].([]object)[0]["port"] != 80 {
		t.Fatal(rule)
	}
	from := specs["b"]["ingress"].([]object)[0]["from"].([]object)[0]
	if from["podSelector"].(object)["matchLabels"].(map[string]string)["app"] != "a" {
		t.Fatal(from)
	}
	g.Nodes[2].Labels = map[string]string{"app": "a", "env": "test"}
	if _, err := g.Preview(); err == nil {
		t.Fatal("ambiguous selector")
	}
	g.Nodes[2].Labels = nil
	if _, err := g.Preview(); err == nil {
		t.Fatal("empty selector")
	}
}
func TestValidation(t *testing.T) {
	a, b := node("a", "n"), node("b", "n")
	for _, bad := range [][]Edge{
		{edge(a, b), edge(a, b)}, {{a.ID, b.ID, 0, "TCP", ""}}, {{a.ID, b.ID, 53, "ICMP", ""}}, {{a.ID, "missing", 80, "TCP", ""}},
	} {
		if (Graph{[]Node{a, b}, bad}).Validate() == nil {
			t.Fatal(bad)
		}
	}
}
func TestAnalysis(t *testing.T) {
	g := Graph{}
	for _, s := range []string{"a", "b", "c", "d", "e", "f", "idle"} {
		g.Nodes = append(g.Nodes, node(s, "n"))
	}
	n := g.Nodes
	for _, p := range [][2]int{{0, 1}, {1, 2}, {0, 2}, {3, 4}, {3, 5}, {4, 5}, {2, 3}} {
		g.Edges = append(g.Edges, edge(n[p[0]], n[p[1]]))
	}
	if !reflect.DeepEqual(g.Path(n[0].ID, n[5].ID), []string{n[0].ID, n[2].ID, n[3].ID, n[5].ID}) || len(g.Path(n[5].ID, n[0].ID)) != 0 {
		t.Fatal("directed shortest path")
	}
	groups := g.Segments()
	for i, group := range []int{1, 1, 1, 2, 2, 2, 3} {
		if groups[n[i].ID] != group {
			t.Fatal(groups)
		}
	}
}
