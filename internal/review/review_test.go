package review

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/labels"
	"kuseg/internal/topology"
)

func policy(name, spec string) map[string]any {
	var data map[string]any
	if err := json.Unmarshal([]byte(spec), &data); err != nil {
		panic(err)
	}
	return map[string]any{"metadata": map[string]string{"name": name}, "spec": data}
}

func TestDirectionAndAdditiveRules(t *testing.T) {
	pods := []Pod{{"api-1", "api", labels.Set{"component": "api"}}, {"web-1", "web", labels.Set{"component": "web"}}}
	inputs := []map[string]any{
		policy("deny-in", `{"podSelector":{},"ingress":[]}`),
		policy("allow-web", `{"podSelector":{"matchExpressions":[{"key":"component","operator":"In","values":["web"]}]},"ingress":[{}]}`),
		policy("deny-api-out", `{"podSelector":{"matchLabels":{"component":"api"}},"policyTypes":["Egress"]}`),
	}
	r := Analyze(pods, inputs, topology.Graph{})
	if len(r.Findings) != 2 || r.Incomplete {
		t.Fatal(r)
	}
	gap, rule := r.Findings[0], r.Findings[1]
	if gap.Direction != "egress" || gap.Mask[0] != 2 || gap.Count != 1 || !gap.High || len(gap.Drafts) > 0 {
		t.Fatal(gap)
	}
	if rule.Policy != "allow-web" || !rule.High || rule.Mask[0] != 2 || rule.Rules[0] != (Rule{0, "any", "any"}) {
		t.Fatal(rule)
	}
}

func TestBroadRules(t *testing.T) {
	inputs := []map[string]any{policy("sample", `{
 "podSelector":{},
 "ingress":[{"from":[{"namespaceSelector":{},"podSelector":{"matchLabels":{"app":"web"}}}],"ports":[{"port":443}]}],
 "egress":[
   {"to":[{"podSelector":{}}],"ports":[{"port":"http"}]},
   {"to":[{"namespaceSelector":{}}],"ports":[{"port":80}]},
   {"to":[{"ipBlock":{"cidr":"::/0","except":["fe80::/10"]}}],"ports":[{"protocol":"UDP"}]},
   {"to":[{"ipBlock":{"cidr":"0.0.0.0/0"}}]},
   {"to":[{"podSelector":{"matchLabels":{"app":"db"}}}],"ports":[]}
 ]}`)}
	r := Analyze([]Pod{{Name: "api"}}, inputs, topology.Graph{})
	if len(r.Findings) != 1 || r.Findings[0].Direction != egress {
		t.Fatal(r)
	}
	want := []Rule{{0, "local", ""}, {1, "namespaces", ""}, {2, "cidrExcept", "protocol"}, {3, "cidr", "any"}, {4, "", "any"}}
	got := r.Findings[0].Rules
	if fmt.Sprint(want) != fmt.Sprint(got) {
		t.Fatal(got)
	}
}

func TestIncompleteAndEmpty(t *testing.T) {
	pods := []Pod{{Name: "api"}}
	r := Analyze(pods, []map[string]any{policy("bad", `{"podSelector":{"matchExpressions":[{"key":"app","operator":"bogus"}]}}`)}, topology.Graph{})
	if !r.Incomplete || len(r.Findings) > 0 {
		t.Fatal(r)
	}
	if len(Analyze(nil, nil, topology.Graph{}).Findings) > 0 {
		t.Fatal("empty namespace")
	}
	deny := policy("both", `{"policyTypes":["Ingress","Egress"],"podSelector":{}}`)
	if len(Analyze(pods, []map[string]any{deny}, topology.Graph{}).Findings) > 0 {
		t.Fatal("deny-all flagged")
	}
}

func TestDraftAndPartialRollout(t *testing.T) {
	makeNode := func(name string) topology.Node {
		return topology.Node{ID: "shop/Deployment/" + name, Name: name, Namespace: "shop", Kind: "Deployment", Labels: map[string]string{"app": name}}
	}
	web, api := makeNode("web"), makeNode("api")
	graph := topology.Graph{Nodes: []topology.Node{web, api}, Edges: []topology.Edge{{From: web.ID, To: api.ID, Protocol: "TCP", Port: 8181}}}
	pods := []Pod{{"api-1", api.ID, labels.Set{"app": "api", "version": "old"}}, {"api-2", api.ID, labels.Set{"app": "api", "version": "new"}}, {"web-1", web.ID, web.Labels}}
	r := Analyze(pods, nil, graph)
	if len(r.Findings) != 2 || len(r.Findings[0].Drafts) != 1 || len(r.Findings[1].Drafts) != 1 {
		t.Fatal(r)
	}
	for _, f := range r.Findings {
		draft, _ := json.Marshal(f.Drafts[0].Policy)
		other := "egress"
		if f.Direction == "egress" {
			other = "ingress"
		}
		if !strings.Contains(string(draft), `"port":8181`) || strings.Contains(string(draft), `"`+other+`"`) {
			t.Fatal(string(draft))
		}
	}
	partial := policy("old", `{"podSelector":{"matchLabels":{"version":"old"}}}`)
	r = Analyze(pods, []map[string]any{partial}, graph)
	for _, f := range r.Findings {
		if f.Direction == "ingress" && (len(f.Drafts) > 0 || f.Count != 2) {
			t.Fatal(f)
		}
	}
	pods = append(pods, Pod{"other", "other", labels.Set{"app": "api"}})
	r = Analyze(pods, nil, graph)
	for _, f := range r.Findings {
		if len(f.Drafts) > 0 {
			t.Fatal("ambiguous selector or peer", f)
		}
	}
}

func TestManyReplicas(t *testing.T) {
	pods := make([]Pod, 5000)
	for i := range pods {
		pods[i] = Pod{Name: fmt.Sprintf("pod-%04d", i), Node: "app"}
	}
	r := Analyze(pods, []map[string]any{policy("open", `{"podSelector":{},"ingress":[{}]}`)}, topology.Graph{})
	if len(r.Findings) != 2 {
		t.Fatal("expected two grouped findings")
	}
	for _, f := range r.Findings {
		if f.Count != 5000 || len(f.Mask) != 625 || f.Mask[624] != 255 {
			t.Fatal(f.Count)
		}
	}
}
