package topology

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDiscoverServices(t *testing.T) {
	r, err := Import([]json.RawMessage{
		[]byte(`{"kind":"Pod","metadata":{"name":"store","labels":{"app.kubernetes.io/name":"postgresql"}},"spec":{"containers":[{"image":"private.invalid:5000/org/postgres:16@sha256:abc","ports":[{"name":"db","containerPort":5432},{"name":"dns","containerPort":5353,"protocol":"UDP"}]}]}}`),
		[]byte(`{"kind":"Service","metadata":{"name":"store"},"spec":{"selector":{"app.kubernetes.io/name":"postgresql"},"ports":[{"port":80,"targetPort":"db"},{"port":53,"protocol":"UDP","targetPort":"dns"},{"port":54,"targetPort":"dns"}]}}`),
		[]byte(`{"kind":"Service","metadata":{"name":"redis","namespace":"other"},"spec":{"selector":{"app.kubernetes.io/name":"postgresql"},"ports":[{"port":6379}]}}`),
		[]byte(`{"kind":"Service","metadata":{"name":"redis"},"spec":{"ports":[{"port":6379}]}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	p := r.Profiles["default/Pod/store"]
	if p.Role != "PostgreSQL" || p.Status != "supported" || len(p.Services) != 3 || len(r.Edges) != 0 {
		t.Fatal(p, r.Edges)
	}
	if p.Services[0] != (Binding{"store", "TCP", 80, 5432}) || p.Services[1].Target != 5353 || p.Services[2].Target != 0 {
		t.Fatal(p.Services)
	}
	out, _ := json.Marshal(r)
	if strings.Contains(string(out), "private.invalid") {
		t.Fatal("exposed registry")
	}
}

func TestRecognitionEvidence(t *testing.T) {
	for _, test := range []struct{ containers, role, status string }{
		{`{"image":"postgres-exporter:1"}`, "", "unknown"},
		{`{"image":"app","ports":[{"containerPort":6379}]}`, "Redis", "likely"},
		{`{"image":"app","ports":[{"containerPort":6379,"protocol":"UDP"}]}`, "", "unknown"},
		{`{"image":"redis:7"},{"image":"postgres:16"}`, "", "conflict"},
		{`{"image":"redis:7"},{"image":"redis:7"}`, "Redis", "likely"},
	} {
		r, err := Import([]json.RawMessage{[]byte(`{"kind":"Pod","metadata":{"name":"test"},"spec":{"containers":[` + test.containers + `]}}`)})
		if err != nil {
			t.Fatal(err)
		}
		p := r.Profiles["default/Pod/test"]
		if p.Role != test.role || p.Status != test.status {
			t.Errorf("%s: %+v", test.containers, p)
		}
	}
}
