package traffic

import (
	"encoding/json"
	"kuseg/internal/reach"
	"strings"
	"testing"
	"time"
)

var pods = []reach.Pod{
	{Name: "a", Node: "n/Deployment/web", UID: "a1", Created: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
	{Name: "b", Node: "n/Deployment/api", UID: "b1"},
	{Name: "c", Node: "n/Deployment/api", UID: "c1"},
}

func TestHubble(t *testing.T) {
	base := `{"flow":{"time":"2026-12-01T12:15:00Z","source":{"namespace":"n","pod_name":"a"},"destination":{"namespace":"n","pod_name":"b"},"verdict":"FORWARDED","is_reply":false,"l4":{"TCP":{"destination_port":8080}},"l7":{"url":"sensitive"}}}`
	items := []string{base, strings.Replace(base, "FORWARDED", "DROPPED", 1),
		strings.Replace(base, "false", "true", 1), strings.Replace(base, "2026", "2025", 1),
		strings.Replace(base, `"n"`, `"other"`, 1),
		strings.Replace(base, `"is_reply":false,`, "", 1),
		`{"time":"2026-12-01T11:00:00Z","source":{"namespace":"n","podName":"a"},"destination":{"namespace":"n","podName":"c"},"isReply":false,"verdict":"FORWARDED","l4":{"tcp":{"destinationPort":8080}}}`,
		`{"node_status":{}}`}
	r, err := Hubble([]byte(strings.Join(items, "\n")), "n", pods)
	if err != nil || len(r.Flows) != 1 || r.Unmatched != 2 || r.Replies != 1 || r.Skipped != 2 {
		t.Fatal(r, err)
	}
	f := r.Flows[0]
	if f.Edge.From != pods[0].Node || f.Edge.To != pods[1].Node || f.Edge.Port != 8080 || f.Forwarded != 2 || f.Dropped != 1 || f.First.Hour() != 11 || f.Last.Hour() != 12 {
		t.Fatal(f)
	}
	data, _ := json.Marshal(r)
	if strings.Contains(string(data), "sensitive") {
		t.Fatal("payload leaked")
	}
	if _, err = Hubble([]byte(base+"\nbroken"), "n", pods); err == nil {
		t.Fatal("invalid log")
	}
}
func TestConntrack(t *testing.T) {
	const snapshot = `{"kind":"KuSegConntrack","context":"k","namespace":"n","time":"2026-12-01T12:00:00Z",
 "connections":[{"src":"a","dst":"b","srcUID":"a1","dstUID":"b1","port":53,"protocol":"UDP"},
 {"src":"a","dst":"b","srcUID":"old","dstUID":"b1","port":53,"protocol":"UDP"}],
 "outside":[{"pod":"b","uid":"b1","direction":"in","port":8080,"protocol":"TCP","count":10,"state":"TIME_WAIT"}]}`
	if _, err := Conntrack([]byte(snapshot), "another", "n", pods); err == nil {
		t.Fatal("mixed contexts")
	}
	report, err := Conntrack([]byte(snapshot), "k", "n", pods)
	if err != nil || len(report.Flows) != 1 || report.Flows[0].Tracked != 1 || report.Unmatched != 1 || len(report.Outside) != 1 || report.Outside[0].Count != 10 {
		t.Fatal(report, err)
	}
}
