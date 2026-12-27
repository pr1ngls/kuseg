package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"kuseg/internal/cluster"
	"kuseg/internal/reach"
)

func TestInventory(t *testing.T) {
	m := &inventory{}
	id := m.add(cluster.Selection{}, []reach.Pod{{Node: "shop/Pod/web", Name: "web"}})
	q := reach.Query{Snapshot: id}
	if _, err := m.evaluate(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	q.Pods = []reach.Pod{}
	if _, err := m.evaluate(context.Background(), q); err == nil {
		t.Fatal("mixed sources accepted")
	}
	m.slots[0].until = time.Now().Add(-time.Minute)
	if _, _, err := m.lookup(id); err == nil {
		t.Fatal("expired inventory")
	}
	id = m.add(cluster.Selection{}, nil)
	for range m.slots {
		m.add(cluster.Selection{}, nil)
	}
	if _, _, err := m.lookup(id); err == nil {
		t.Fatal("inventory exceeds bounds")
	}
}
func TestReachabilityAPI(t *testing.T) {
	t.Setenv("KUBECONFIG", t.TempDir()+"/missing")
	t.Setenv("KUSEG_WRITE_TOKEN_FILE", "")
	h := routes(t.TempDir())
	run := func(body string, code int) reach.Report {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "http://localhost/api/reachability", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatal(w.Code, w.Body.String())
		}
		var report reach.Report
		if code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
		}
		return report
	}
	run(`{"snapshot":"unknown"}`, 400)
	run(`{"approved":true}`, 400)
	report := run(`{"pods":[{"node":"ns/Pod/web","name":"web"},{"node":"ns/Pod/api","name":"api"}],
 "probe":{"from":"ns/Pod/web","to":"ns/Pod/api","protocol":"TCP","port":8080},
 "changes":[{"metadata":{"name":"deny","namespace":"ns"},"spec":{"podSelector":{}}}]}`, 200)
	if report.Dependencies.Lost != 1 {
		t.Fatal(report)
	}
}
