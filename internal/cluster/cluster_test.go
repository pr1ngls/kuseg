package cluster

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func testReader(t *testing.T, handler http.HandlerFunc) Reader {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	data := fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: demo
contexts:
- name: demo
  context: {cluster: fixture, user: test, namespace: shop}
clusters:
- name: fixture
  cluster:
    server: https://127.0.0.1:1
    certificate-authority-data: %s
users:
- name: test
  user: {token: private-token}
`, base64.StdEncoding.EncodeToString(cert))
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return Reader{Kubeconfig: path, OnlyContext: "demo", LoopbackTarget: strings.TrimPrefix(server.URL, "https://")}
}

func TestSnapshot(t *testing.T) {
	var calls atomic.Int32
	reader := testReader(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer private-token" || r.URL.Query().Get("limit") != "200" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		var items, token string
		switch r.URL.Path {
		case "/api/v1/namespaces":
			items = `{"metadata":{"name":"shop"}}`
		case "/apis/apps/v1/namespaces/shop/deployments":
			items = `{"metadata":{"name":"web","uid":"d"},"spec":{"template":{"metadata":{"labels":{"app":"web"}},"spec":{"containers":[{"env":[{"value":"http://user:private@api"}]}]}}}}`
		case "/apis/apps/v1/namespaces/shop/replicasets":
			items = `{"metadata":{"name":"web-rs","uid":"rs","ownerReferences":[{"controller":true,"uid":"d","kind":"Deployment"}]}}`
		case "/api/v1/namespaces/shop/pods":
			if r.URL.Query().Get("continue") == "" {
				token = "next"
				items = `{"metadata":{"name":"web-child","labels":{"extra":"private"},"ownerReferences":[{"controller":true,"uid":"rs","kind":"ReplicaSet"}]}}`
			} else {
				items = `{"metadata":{"name":"api","labels":{"app":"api"}},"spec":{"containers":[{"ports":[{"name":"http","containerPort":8080}]}]}},{"metadata":{"name":"sys"},"spec":{"hostNetwork":true}}`
			}
		case "/api/v1/namespaces/shop/services":
			items = `{"metadata":{"name":"api"},"spec":{"selector":{"app":"api"},"ports":[{"port":80,"targetPort":8080}]}}`
		case "/apis/networking.k8s.io/v1/namespaces/shop/networkpolicies":
			items = `{"metadata":{"name":"deny","resourceVersion":"42","annotations":{"note":"private"}},"spec":{"podSelector":{},"policyTypes":["Ingress"]}}`
		case "/apis/apps/v1/namespaces/shop/daemonsets", "/apis/apps/v1/namespaces/shop/statefulsets", "/apis/batch/v1/namespaces/shop/jobs":
		default:
			t.Errorf("unexpected resource %s", r.URL)
		}
		fmt.Fprintf(w, `{"apiVersion":"v1","kind":"List","metadata":{"continue":%q},"items":[%s]}`, token, items)
	})
	options, err := reader.Contexts()
	if err != nil || len(options) != 1 || options[0] != (Context{"demo", "shop", true}) || calls.Load() != 0 {
		t.Fatal(options, err)
	}
	for _, s := range []Selection{{"", "shop"}, {"other", "shop"}, {"demo", ""}, {"demo", "../secrets"}} {
		if _, err := reader.Snapshot(context.Background(), s); err == nil || calls.Load() != 0 {
			t.Fatal(s)
		}
	}
	ns, err := reader.Namespaces(context.Background(), "demo")
	if err != nil || len(ns) != 1 || ns[0] != "shop" {
		t.Fatal(ns, err)
	}
	snapshot, err := reader.Snapshot(context.Background(), Selection{"demo", "shop"})
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Policies) != 1 || snapshot.Policies[0]["metadata"].(map[string]any)["resourceVersion"] != "42" {
		t.Fatal("missing policy revision")
	}
	if len(snapshot.Endpoints) != 2 || snapshot.Endpoints[1].Labels["extra"] != "private" || snapshot.Endpoints[1].Node != "shop/Deployment/web" || len(snapshot.Endpoints[0].Ports) != 1 || snapshot.Endpoints[0].Ports[0].Number != 8080 || snapshot.Endpoints[0].Ports[0].Protocol != "TCP" {
		t.Fatal(snapshot.Endpoints)
	}
	report := snapshot.Review
	if len(report.Pods) != 2 || report.Excluded != 1 || report.Pods[1].Node != "shop/Deployment/web" || len(report.Findings) != 1 || report.Findings[0].Direction != "egress" || report.Findings[0].Count != 2 {
		t.Fatal(report)
	}
	data, _ := json.Marshal(snapshot)
	if len(snapshot.Nodes) != 2 || len(snapshot.Edges) != 1 || snapshot.Edges[0].Port != 8080 || snapshot.Edges[0].Origin != "cluster" || len(snapshot.Policies) != 1 || strings.Contains(string(data), "private") || len(snapshot.Warnings) != 2 || calls.Load() != 10 {
		t.Fatal(string(data), calls.Load())
	}
	if len(snapshot.Blocked) != 1 || snapshot.Blocked[0].Edge.Port != 8080 || snapshot.Blocked[0].Example == nil {
		t.Fatal(snapshot.Blocked)
	}
}

func TestForbidden(t *testing.T) {
	reader := testReader(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","code":403,"reason":"Forbidden","message":"private"}`)
	})
	s, err := reader.Snapshot(context.Background(), Selection{"demo", "shop"})
	if err == nil || !strings.Contains(err.Error(), "RBAC") || strings.Contains(err.Error(), "private") || len(s.Nodes) != 0 {
		t.Fatal(s, err)
	}
}

func TestRejectUnsafeConfig(t *testing.T) {
	r := testReader(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") })
	orig, _ := os.ReadFile(r.Kubeconfig)
	for _, data := range []string{
		strings.Replace(string(orig), "https://", "http://", 1),
		strings.Replace(string(orig), "certificate-authority-data:", "insecure-skip-tls-verify: true\n    certificate-authority-data:", 1),
		strings.Replace(string(orig), "{token: private-token}", "{exec: {command: disabled}}", 1),
	} {
		if err := os.WriteFile(r.Kubeconfig, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := r.client("demo"); err == nil {
			t.Fatal("accepted unsafe config")
		}
	}
}

func TestRedirectAndCancellation(t *testing.T) {
	var calls atomic.Int32
	r := testReader(t, func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		if req.URL.Path != "/api/v1/namespaces" {
			t.Error("redirect followed")
		}
		http.Redirect(w, req, "/redirected", http.StatusTemporaryRedirect)
	})
	if _, err := r.Namespaces(context.Background(), "demo"); err == nil || calls.Load() != 1 {
		t.Fatal(err, calls.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Namespaces(ctx, "demo"); err == nil || calls.Load() != 1 {
		t.Fatal(err, calls.Load())
	}
	r.OnlyContext = "missing"
	if _, err := r.Contexts(); err == nil {
		t.Fatal("unavailable context")
	}
}

func TestReviewSurvivesLargeGraph(t *testing.T) {
	reader := testReader(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var items []map[string]any
		token := ""
		if r.URL.Path == "/api/v1/namespaces/shop/pods" {
			start := map[string]int{"": 0, "page2": 200, "page3": 400}[r.URL.Query().Get("continue")]
			token = map[int]string{0: "page2", 200: "page3"}[start]
			for i := start; i < min(start+200, 501); i++ {
				items = append(items, map[string]any{"metadata": map[string]string{"name": fmt.Sprintf("pod-%04d", i)}})
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"kind": "List", "apiVersion": "v1", "metadata": map[string]string{"continue": token}, "items": items})
	})
	s, err := reader.Snapshot(context.Background(), Selection{"demo", "shop"})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Nodes) != 0 || len(s.Review.Pods) != 501 || len(s.Review.Findings) != 2 || len(s.Warnings) == 0 {
		t.Fatal("expected recommendations without graph")
	}
	for _, f := range s.Review.Findings {
		if f.Count != 501 || len(f.Drafts) > 0 || f.Mask[62] != 31 {
			t.Fatal(f)
		}
	}
}
