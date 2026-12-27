// Package traffic reduces passive observations to workload-level evidence.
// Events are not requests. A flow never authorizes a policy change.
package traffic

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"kuseg/internal/reach"
	"kuseg/internal/topology"
)

type Flow struct {
	Edge      topology.Edge `json:"edge"`
	Forwarded int           `json:"forwarded"`
	Dropped   int           `json:"dropped"`
	Tracked   int           `json:"tracked"`
	First     time.Time     `json:"first"`
	Last      time.Time     `json:"last"`
}
type Outside struct {
	Pod       string `json:"pod"`
	Direction string `json:"direction"`
	Protocol  string `json:"protocol"`
	Port      int    `json:"port"`
	State     string `json:"state"`
	Count     int    `json:"count"`
}
type Report struct {
	Outside   []Outside  `json:"outside,omitempty"`
	Source    string     `json:"source"`
	First     *time.Time `json:"first,omitempty"`
	Last      *time.Time `json:"last,omitempty"`
	Flows     []Flow     `json:"flows"`
	Skipped   int        `json:"skipped"`
	Replies   int        `json:"replies"`
	Unmatched int        `json:"unmatched"`
}
type aggregate struct {
	Report
	pods  map[string]reach.Pod
	flows map[topology.Edge]*Flow
}

func collect(source string, pods []reach.Pod) *aggregate {
	a := &aggregate{Report: Report{Source: source, Flows: []Flow{}}, pods: map[string]reach.Pod{}, flows: map[topology.Edge]*Flow{}}
	for _, p := range pods {
		a.pods[p.Name] = p
	}
	return a
}
func (a *aggregate) stamp(t time.Time) {
	if a.First == nil || a.First.After(t) {
		a.First = &t
	}
	if a.Last == nil || a.Last.Before(t) {
		a.Last = &t
	}
}
func (a *aggregate) add(src, dst, srcUID, dstUID, proto string, port int, verdict string, t time.Time) {
	s, ok := a.pods[src]
	d, found := a.pods[dst]
	if !ok || !found || s.Created.After(t) || d.Created.After(t) || srcUID != "" && s.UID != srcUID || dstUID != "" && d.UID != dstUID {
		a.Unmatched++
		return
	}
	proto = strings.ToUpper(proto)
	if port < 1 || port > 65535 || proto != "TCP" && proto != "UDP" && proto != "SCTP" || src == dst {
		a.Skipped++
		return
	}
	edge := topology.Edge{From: s.Node, To: d.Node, Protocol: proto, Port: port, Origin: "traffic"}
	f := a.flows[edge]
	if f == nil {
		if len(a.flows) >= 5000 {
			a.Skipped++
			return
		}
		f = &Flow{Edge: edge, First: t, Last: t}
		a.flows[edge] = f
	}
	if t.Before(f.First) {
		f.First = t
	}
	if t.After(f.Last) {
		f.Last = t
	}
	switch verdict {
	case "FORWARDED":
		f.Forwarded++
	case "DROPPED":
		f.Dropped++
	case "TRACKED":
		f.Tracked++
	}
}
func (a *aggregate) finish() Report {
	for _, f := range a.flows {
		a.Flows = append(a.Flows, *f)
	}
	sort.Slice(a.Flows, func(i, j int) bool {
		x, y := a.Flows[i].Edge, a.Flows[j].Edge
		if x.From != y.From {
			return x.From < y.From
		}
		if x.To != y.To {
			return x.To < y.To
		}
		if x.Port != y.Port {
			return x.Port < y.Port
		}
		return x.Protocol < y.Protocol
	})
	return a.Report
}

// Conntrack consumes one atomic snapshot from the local kind helper. Do not
// sum successive snapshots, since a connection may persist across polls.
func Conntrack(data []byte, context, namespace string, pods []reach.Pod) (Report, error) {
	var s struct {
		Kind, Context, Namespace string
		Outside                  []struct {
			Outside
			UID string
		}
		Time        time.Time
		Connections []struct {
			Src, Dst, SrcUID, DstUID, Protocol string
			Port                               int
		}
	}
	if json.Unmarshal(data, &s) != nil || s.Kind != "KuSegConntrack" || s.Context != context || s.Namespace != namespace || s.Time.IsZero() || s.Connections == nil {
		return Report{}, errors.New("Файл conntrack не соответствует контексту или namespace.")
	}
	a := collect("conntrack", pods)
	a.stamp(s.Time)
	for _, o := range s.Outside {
		p, ok := a.pods[o.Pod]
		if !ok || o.UID == "" || p.UID != o.UID || p.Created.After(s.Time) {
			a.Unmatched++
			continue
		}
		if o.Count <= 0 || o.Port < 1 || o.Port > 65535 || o.Direction != "in" && o.Direction != "out" {
			a.Skipped++
			continue
		}
		a.Outside = append(a.Outside, o.Outside)
	}
	for _, c := range s.Connections {
		if c.SrcUID == "" || c.DstUID == "" {
			a.Skipped++
			continue
		}
		a.add(c.Src, c.Dst, c.SrcUID, c.DstUID, c.Protocol, c.Port, "TRACKED", s.Time)
	}
	return a.finish(), nil
}

type endpoint struct {
	Namespace    string
	Pod          string `json:"pod_name"`
	PodCamel     string `json:"podName"`
	Cluster      string `json:"cluster_name"`
	ClusterCamel string `json:"clusterName"`
}

func (e endpoint) name() string {
	if e.Pod != "" {
		return e.Pod
	}
	return e.PodCamel
}
func (e endpoint) cluster() string {
	if e.Cluster != "" {
		return e.Cluster
	}
	return e.ClusterCamel
}

type packet struct {
	Port  int `json:"destination_port"`
	Camel int `json:"destinationPort"`
	Flags struct{ SYN, ACK bool }
}
type event struct {
	Time                time.Time
	Source, Destination endpoint
	Verdict             string
	Reply               *bool `json:"is_reply"`
	Camel               *bool `json:"isReply"`
	Legacy              *bool `json:"reply"`
	L4                  map[string]packet
}

func (a *aggregate) hubble(e event, namespace string) {
	if e.Time.IsZero() || e.Verdict != "FORWARDED" && e.Verdict != "DROPPED" || len(e.L4) != 1 {
		a.Skipped++
		return
	}
	s, d := e.Source, e.Destination
	if s.Namespace != namespace || d.Namespace != namespace || s.cluster() != d.cluster() {
		a.Unmatched++
		return
	}
	a.stamp(e.Time)
	reply := e.Reply
	if reply == nil {
		reply = e.Camel
	}
	if reply == nil {
		reply = e.Legacy
	}
	if reply != nil && *reply {
		a.Replies++
		return
	}
	for proto, p := range e.L4 {
		// Missing direction is ambiguous except for an initiating TCP SYN.
		if reply == nil && !(strings.EqualFold(proto, "tcp") && p.Flags.SYN && !p.Flags.ACK) {
			a.Skipped++
			return
		}
		if p.Port == 0 {
			p.Port = p.Camel
		}
		a.add(s.name(), d.name(), "", "", proto, p.Port, e.Verdict, e.Time)
	}
}

// Hubble accepts one JSON object per line, either a GetFlowsResponse envelope
// or a standalone flow. Payloads, IP addresses and L7 fields are discarded.
func Hubble(data []byte, namespace string, pods []reach.Pod) (Report, error) {
	a := collect("hubble", pods)
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(make([]byte, 4096), 1<<20)
	line := 0
	for lines.Scan() {
		line++
		if len(bytes.TrimSpace(lines.Bytes())) == 0 {
			continue
		}
		var wrapper struct {
			Flow *event
			Time time.Time
		}
		if json.Unmarshal(lines.Bytes(), &wrapper) != nil {
			return Report{}, fmt.Errorf("Некорректный JSON Hubble в строке %d.", line)
		}
		if wrapper.Flow != nil {
			if wrapper.Flow.Time.IsZero() {
				wrapper.Flow.Time = wrapper.Time
			}
			a.hubble(*wrapper.Flow, namespace)
		} else {
			var raw event
			if json.Unmarshal(lines.Bytes(), &raw) != nil {
				return Report{}, fmt.Errorf("Некорректное событие в строке %d.", line)
			}
			a.hubble(raw, namespace)
		}
	}
	if lines.Err() != nil {
		return Report{}, errors.New("Строка Hubble превышает 1 МиБ.")
	}
	if line == 0 {
		return Report{}, errors.New("Пустой журнал Hubble.")
	}
	return a.finish(), nil
}
