package cluster

import (
	"context"
	"fmt"
	"kuseg/internal/reach"
	"net/http"
	"testing"
)

func TestNetworkStatsScope(t *testing.T) {
	r := testReader(t, func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "GET" || req.Header.Get("Authorization") != "Bearer private-token" {
			t.Errorf("unexpected access")
		}
		switch req.URL.Path {
		case "/api/v1/nodes/worker/proxy/stats/summary":
			fmt.Fprint(w, `{"pods":[
   {"podRef":{"uid":"v1","name":"api","namespace":"shop"},"network":{"time":"2026-01-01T00:00:00Z","rxBytes":0,"txBytes":88}},
   {"podRef":{"uid":"v1","name":"api","namespace":"another"},"network":{"time":"2026-01-01T00:00:00Z","rxBytes":19,"txBytes":98}},
   {"podRef":{"uid":"v2","name":"api","namespace":"shop"},"network":{"time":"2026-01-01T00:00:00Z","rxBytes":13,"txBytes":55}},
   {"podRef":{"uid":"v3","name":"db","namespace":"shop"},"network":{"time":"2026-01-01T00:00:00Z","rxBytes":55}}]}`)
		case "/api/v1/nodes/worker2/proxy/stats/summary":
			w.WriteHeader(403)
		default:
			t.Errorf("unexpected path %s", req.URL)
		}
	})
	counters, warnings := r.NetworkStats(context.Background(), Selection{"demo", "shop"}, []reach.Pod{
		{Name: "api", UID: "v1", Host: "worker"}, {Name: "db", UID: "v3", Host: "worker"}, {Name: "x", Host: "worker2", UID: "v4"},
	})
	if len(counters) != 1 || counters[0].RX != 0 || counters[0].TX != 88 || len(warnings) != 2 {
		t.Fatal(counters, warnings)
	}
}
