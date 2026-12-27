package reach

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"kuseg/internal/topology"
)

const web = "shop/Deployment/web"
const api = "shop/Deployment/api"

func fixture() Query {
	return Query{
		Pods: []Pod{
			{Node: web, Name: "web-1", Labels: map[string]string{"app": "web"}},
			{Node: api, Name: "api-1", Labels: map[string]string{"app": "api"}, Ports: []Port{{"http", "TCP", 8080}}},
		},
		Edges: []topology.Edge{{From: web, To: api, Port: 8080, Protocol: "TCP"}},
	}
}
func policy(name, spec string) Policy {
	var p Policy
	p.Metadata.Namespace = "shop"
	p.Metadata.Name = name
	p.Spec = json.RawMessage(spec)
	return p
}
func evaluate(t *testing.T, q Query) Report {
	t.Helper()
	report, err := Evaluate(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return report
}
func TestDirect(t *testing.T) {
	for _, tc := range []struct {
		name, spec string
		want       verdict
	}{
		{"default ingress", `{"podSelector":{}}`, deny},
		{"one empty rule", `{"podSelector":{},"ingress":[{}]}`, allow},
		{"irrelevant direction", `{"podSelector":{"matchLabels":{"app":"web"}},"ingress":[]}`, allow},
		{"empty egress not defaulted", `{"podSelector":{"matchLabels":{"app":"web"}},"egress":[]}`, allow},
		{"explicit empty egress", `{"podSelector":{"matchLabels":{"app":"web"}},"policyTypes":["Egress"],"egress":[]}`, deny},
		{"implicit egress", `{"podSelector":{"matchLabels":{"app":"web"}},"egress":[{"ports":[{"port":443}]}]}`, deny},
		{"default TCP", `{"podSelector":{},"ingress":[{"ports":[{"port":8080}]}]}`, allow},
		{"range upper", `{"podSelector":{},"ingress":[{"ports":[{"port":8000,"endPort":8080}]}]}`, allow},
		{"range outside", `{"podSelector":{},"ingress":[{"ports":[{"port":8000,"endPort":8079}]}]}`, deny},
		{"named egress", `{"podSelector":{},"policyTypes":["Egress"],"egress":[{"ports":[{"port":"http"}]}]}`, allow},
		{"named mismatch", `{"podSelector":{},"ingress":[{"ports":[{"port":"metrics"}]}]}`, deny},
		{"protocol only", `{"podSelector":{},"ingress":[{"ports":[{"protocol":"UDP"}]}]}`, deny},
		{"or peers", `{"podSelector":{},"ingress":[{"from":[{"podSelector":{"matchLabels":{"app":"a"}}},{"podSelector":{"matchExpressions":[{"key":"app","operator":"In","values":["web"]}]}}]}]}`, allow},
		{"no mixing rules", `{"podSelector":{},"ingress":[{"from":[{"podSelector":{"matchLabels":{"app":"api"}}}],"ports":[{"port":8080}]},{"ports":[{"port":80}]}]}`, deny},
		{"cidr", `{"podSelector":{},"ingress":[{"from":[{"ipBlock":{"cidr":"0.0.0.0/0"}}]}]}`, unknown},
		{"unknown label", `{"podSelector":{},"ingress":[{"from":[{"namespaceSelector":{"matchLabels":{"team":"payments"}}}]}]}`, unknown},
		{"known mismatch dominates", `{"podSelector":{},"ingress":[{"from":[{"namespaceSelector":{"matchLabels":{"team":"payments","kubernetes.io/metadata.name":"other"}}}]}]}`, deny},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := fixture()
			q.Policies = []Policy{policy("p", tc.spec)}
			var want Counts
			want.add(tc.want)
			if got := evaluate(t, q); got.Dependencies.Before != want {
				t.Fatal(got.Rows[0])
			}
		})
	}
}
func TestIPBlock(t *testing.T) {
	for _, tc := range []struct {
		name, block string
		want        verdict
	}{
		{"all ipv4", `{"cidr":"0.0.0.0/0"}`, allow},
		{"subnet contains pod", `{"cidr":"10.244.0.0/24"}`, allow},
		{"except pod address", `{"cidr":"10.244.0.0/24","except":["10.244.0.5/32"]}`, deny},
		{"other subnet", `{"cidr":"192.168.0.0/16"}`, deny},
		{"ipv6 only", `{"cidr":"::/0"}`, deny},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := fixture()
			q.Pods[0].IPs = []string{"10.244.0.5"}
			q.Pods[1].IPs = []string{"10.244.0.6"}
			q.Policies = []Policy{policy("in", `{"podSelector":{},"ingress":[{"from":[{"ipBlock":`+tc.block+`}]}]}`)}
			var want Counts
			want.add(tc.want)
			if got := evaluate(t, q); got.Dependencies.Before != want {
				t.Fatal(got.Rows[0])
			}
		})
	}
	q := fixture()
	q.Policies = []Policy{policy("in", `{"podSelector":{},"ingress":[{"from":[{"ipBlock":{"cidr":"0.0.0.0/0"}}]}]}`)}
	if got := evaluate(t, q); got.Dependencies.Before.Unknown != 1 {
		t.Fatal("unknown pod addresses", got)
	}
}

func TestNamespacedPeers(t *testing.T) {
	q := fixture()
	q.Pods[0].Node = "outside/Pod/web"
	q.Edges[0].From = q.Pods[0].Node
	for _, tc := range []struct {
		peer      string
		permitted int
	}{
		{`{"podSelector":{}}`, 0},
		{`{"namespaceSelector":{}}`, 1},
		{`{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"outside"}},"podSelector":{"matchLabels":{"app":"api"}}}`, 0},
		{`{"namespaceSelector":{"matchExpressions":[{"key":"kubernetes.io/metadata.name","operator":"In","values":["outside"]}]},"podSelector":{"matchLabels":{"app":"web"}}}`, 1},
	} {
		q.Policies = []Policy{policy("in", `{"podSelector":{},"ingress":[{"from":[`+tc.peer+`]}]}`)}
		if got := evaluate(t, q); got.Dependencies.Before.Allowed != tc.permitted {
			t.Fatal(got)
		}
	}
}

func TestChangeSets(t *testing.T) {
	q := fixture()
	denyIn := policy("in", `{"podSelector":{}}`)
	allowIn := policy("extra", `{"podSelector":{},"ingress":[{}]}`)
	denyOut := policy("out", `{"podSelector":{},"policyTypes":["Egress"]}`)
	q.Policies = []Policy{denyIn, allowIn}
	q.Changes = []Policy{denyOut}
	r := evaluate(t, q)
	if r.Dependencies.Lost != 1 || !strings.Contains(r.Rows[0].Example.After, "shop/out") || !strings.Contains(r.Rows[0].Example.Before, "extra ingress[0]") {
		t.Fatal(r)
	}
	q.Changes = []Policy{policy("extra", "null")}
	if evaluate(t, q).Dependencies.Lost != 1 {
		t.Fatal("removal")
	}
	q.Changes = []Policy{policy("extra", `{"podSelector":{}}`)}
	if evaluate(t, q).Dependencies.Lost != 1 {
		t.Fatal("replacement")
	}
	q.Policies = []Policy{denyIn, denyOut}
	q.Changes = []Policy{allowIn}
	if evaluate(t, q).Dependencies.After.Denied != 1 {
		t.Fatal("both directions required")
	}
	q.Policies = q.Policies[:1]
	if evaluate(t, q).Dependencies.Opened != 1 {
		t.Fatal("union of policies")
	}
}
func TestReplicas(t *testing.T) {
	q := fixture()
	q.Pods = append(q.Pods, Pod{Node: api, Name: "api-2", Labels: map[string]string{"track": "canary"}})
	q.Policies = []Policy{policy("in", `{"podSelector":{"matchLabels":{"track":"canary"}}}`)}
	q.Changes = []Policy{policy("in", `{"podSelector":{"matchLabels":{"app":"api"}}}`)}
	r := evaluate(t, q)
	if r.Dependencies.Before != (Counts{1, 1, 0}) || r.Dependencies.Opened != 1 || r.Dependencies.Lost != 1 {
		t.Fatal(r)
	}
	q.Snapshot = "test"
	q.Probe = &topology.Edge{From: web, To: "shop/Pod/api-2", Protocol: "UDP", Port: 53}
	if r = evaluate(t, q); r.Dependencies.Opened != 1 || r.Dependencies.Lost != 0 {
		t.Fatal(r)
	}
	q.Probe.To = "shop/Pod/not-running"
	if evaluate(t, q).Missing != 1 {
		t.Fatal("missing pod")
	}
	q.Probe.To = web
	if evaluate(t, q).Dependencies.Before.Allowed != 1 {
		t.Fatal("self")
	}
}

func TestOutsideAndBounds(t *testing.T) {
	q := fixture()
	q.Edges = nil
	q.Changes = []Policy{policy("in", `{"podSelector":{}}`)}
	if r := evaluate(t, q); r.Other.Lost != 1 || len(r.Examples) != 1 || r.Examples[0].Port != 8080 {
		t.Fatal(r)
	}
	q.Changes = nil
	q.Pods = append(q.Pods, make([]Pod, 708)...)
	for i := range q.Pods {
		q.Pods[i] = Pod{Name: fmt.Sprint(i), Node: web, Ports: []Port{{"", "SCTP", 3000}}}
	}
	if r := evaluate(t, q); !r.Truncated || r.Other.Before.Allowed != 500000 || len(r.Examples) > 10 {
		t.Fatal(r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Evaluate(ctx, q); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestInvalidInput(t *testing.T) {
	for _, spec := range []string{`null`, `{}`, `{"podSelector":{},"bad":1}`, `{"podSelector":{},"ingress":[{"ports":[{"port":"http","endPort":4}]}]}`, `{"podSelector":{},"policyTypes":["other"]}`, `{"podSelector":{},"ingress":[{"from":[{}]}]}`} {
		q := fixture()
		q.Policies = []Policy{policy("bad", spec)}
		if _, err := Evaluate(context.Background(), q); err == nil {
			t.Fatal(spec)
		}
	}
}
