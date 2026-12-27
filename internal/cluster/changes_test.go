package cluster

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Exercise the actual client-go request encoding against a local TLS API.
func TestConfirmedPolicyAndRollback(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(fmt.Sprintf("existing=%v", existing), func(t *testing.T) {
			var writes, checks atomic.Int32
			var changed atomic.Bool
			reader := testReader(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				const base = "/apis/networking.k8s.io/v1/namespaces/shop/networkpolicies"
				if r.URL.Path != base+"/kuseg-web" && !(r.Method == "POST" && r.URL.Path == base) {
					t.Errorf("wrong target %s", r.URL)
				}
				revision := 1 + writes.Load()
				if changed.Load() {
					revision++
				}
				if r.Method == "GET" {
					if !existing && writes.Load() == 0 {
						w.WriteHeader(404)
						fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
						return
					}
					fmt.Fprintf(w, `{"kind":"NetworkPolicy","apiVersion":"networking.k8s.io/v1","metadata":{"name":"kuseg-web","namespace":"shop","annotations":{"keep":"yes"},"uid":"a","resourceVersion":"%d"},"spec":{"podSelector":{}}}`, revision)
					return
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				if r.Method == "DELETE" {
					pre := body["preconditions"].(map[string]any)
					if existing || pre["uid"] != "a" || pre["resourceVersion"] != "2" {
						t.Errorf("unexpected delete %v", body)
					}
					writes.Add(1)
					fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
					return
				}
				meta := body["metadata"].(map[string]any)
				spec := body["spec"].(map[string]any)
				if (writes.Load() == 0) != (spec["ingress"] != nil) {
					t.Errorf("unexpected spec %v", spec)
				}
				if existing {
					if r.Method != "PUT" || meta["resourceVersion"] != fmt.Sprint(revision) || meta["annotations"].(map[string]any)["keep"] != "yes" {
						t.Errorf("metadata %v", meta)
					}
				} else if r.Method != "POST" || meta["labels"].(map[string]any)[managed] != "kuseg" {
					t.Error(meta)
				}
				if r.URL.Query().Get("fieldValidation") != "Strict" {
					t.Error("missing strict validation")
				}
				if r.URL.Query().Get("dryRun") == "All" {
					checks.Add(1)
				} else {
					writes.Add(1)
				}
				meta["uid"] = "a"
				meta["resourceVersion"] = fmt.Sprint(revision + 1)
				json.NewEncoder(w).Encode(body)
			})
			m := NewChanges(reader)
			ctx := context.Background()
			p := Proposal{Selection: Selection{"demo", "shop"}, Name: "kuseg-web", Generated: true, Spec: map[string]any{"podSelector": map[string]any{}, "ingress": []any{map[string]any{}}}}
			if existing {
				if _, err := m.Prepare(ctx, p); err != stale {
					t.Fatal(err)
				}
				p.Version = "1"
				if _, err := m.Prepare(ctx, p); err == nil {
					t.Fatal("generated policy took ownership")
				}
				p.Generated = false
			}
			plan, err := m.Prepare(ctx, p)
			if err != nil || plan.After == nil || checks.Load() != 1 || writes.Load() != 0 {
				t.Fatal(plan, err)
			}
			for _, a := range []Approval{{plan.ID, "shop", false}, {plan.ID, "test", true}, {"other", "shop", true}} {
				if _, err = m.Confirm(ctx, a); err == nil || writes.Load() != 0 {
					t.Fatal(a)
				}
			}
			approval := Approval{plan.ID, "shop", true}
			result, err := m.Confirm(ctx, approval)
			if err != nil || result.Version != "2" || result.Undo == "" || writes.Load() != 1 {
				t.Fatal(result, err)
			}
			if _, err = m.Confirm(ctx, approval); err != expired {
				t.Fatal("replay", err)
			}
			changed.Store(true)
			if _, err = m.RollbackPlan(ctx, result.Undo); err != stale {
				t.Fatal("stale rollback", err)
			}
			changed.Store(false)
			reverse, err := m.RollbackPlan(ctx, result.Undo)
			if err != nil || writes.Load() != 1 || existing != (reverse.After != nil) {
				t.Fatal(reverse, err)
			}
			if existing && (checks.Load() != 2 || reverse.Action != "restore") || !existing && reverse.Action != "delete" {
				t.Fatal(reverse)
			}
			if _, err = m.Confirm(ctx, Approval{reverse.ID, "shop", true}); err != nil || writes.Load() != 2 {
				t.Fatal(err)
			}
			if _, err = m.RollbackPlan(ctx, result.Undo); err != expired {
				t.Fatal("duplicate rollback", err)
			}
		})
	}
}

func TestExpiredPlan(t *testing.T) {
	m := NewChanges(Reader{})
	m.pending["old"] = &change{Plan: Plan{Expires: time.Now().Add(-time.Minute), Selection: Selection{"demo", "shop"}}}
	if _, err := m.Confirm(context.Background(), Approval{"old", "shop", true}); err != expired {
		t.Fatal(err)
	}
}

func TestRejectedDryRunLeavesNoPlan(t *testing.T) {
	for _, status := range []int{200, 403, 422} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			m := NewChanges(testReader(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method != "GET" {
					if r.Method != "PUT" || r.URL.Query().Get("dryRun") != "All" {
						t.Errorf("unexpected write %s %s", r.Method, r.URL)
					}
					if status != 200 {
						w.WriteHeader(status)
						fmt.Fprintf(w, `{"apiVersion":"v1","kind":"Status","status":"Failure","code":%d,"message":"sensitive test value"}`, status)
						return
					}
				}
				fmt.Fprint(w, `{"apiVersion":"networking.k8s.io/v1","kind":"NetworkPolicy","metadata":{"name":"web","namespace":"shop","resourceVersion":"7","uid":"a"},"spec":{"podSelector":{}}}`)
			}))
			p := Proposal{Selection: Selection{"demo", "shop"}, Name: "web", Version: "7", Spec: map[string]any{"podSelector": map[string]any{}}}
			if plan, err := m.Prepare(context.Background(), p); err == nil || plan.ID != "" || len(m.pending) != 0 || strings.Contains(err.Error(), "sensitive test value") {
				t.Fatal(plan, err)
			}
		})
	}
}
