package reach

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"kuseg/internal/topology"
)

type Query struct {
	Snapshot string          `json:"snapshot,omitempty"`
	Pods     []Pod           `json:"pods,omitempty"`
	Policies []Policy        `json:"policies"`
	Changes  []Policy        `json:"changes,omitempty"`
	Edges    []topology.Edge `json:"edges"`
	Probe    *topology.Edge  `json:"probe,omitempty"`
}

type Counts struct {
	Allowed int `json:"allowed"`
	Denied  int `json:"denied"`
	Unknown int `json:"unknown"`
}

func (c *Counts) add(v verdict) {
	switch v {
	case allow:
		c.Allowed++
	case deny:
		c.Denied++
	case unknown:
		c.Unknown++
	}
}

type Delta struct {
	Before Counts `json:"before"`
	After  Counts `json:"after"`
	Lost   int    `json:"lost"`
	Opened int    `json:"opened"`
}

func (d *Delta) add(a, b verdict) {
	d.Before.add(a)
	d.After.add(b)
	if a == allow && b == deny {
		d.Lost++
	}
	if a == deny && b == allow {
		d.Opened++
	}
}

type Example struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Before   string `json:"before"`
	After    string `json:"after"`
}
type Row struct {
	Delta
	Edge    topology.Edge `json:"edge"`
	Example *Example      `json:"example,omitempty"`
}
type Report struct {
	Rows         []Row     `json:"rows"`
	Dependencies Delta     `json:"dependencies"`
	Other        Delta     `json:"other"`
	Examples     []Example `json:"examples"`
	Missing      int       `json:"missing"`
	Truncated    bool      `json:"truncated"`
}

type pair struct{ out, in decision }

func (p pair) result() verdict { return min(p.out.v, p.in.v) }
func (p pair) explain() string {
	describe := func(d decision) string {
		return map[verdict]string{allow: "да", deny: "нет", unknown: "?"}[d.v] + " (" + d.reason + ")"
	}
	return "Egress " + describe(p.out) + " · Ingress " + describe(p.in)
}
func check(model []endpoint, pods []Pod, i, j int, port Port) pair {
	if i == j {
		self := decision{allow, "тот же под"}
		return pair{self, self}
	}
	src, dst := pods[i], pods[j]
	return pair{model[i].out.check(src.namespace(), dst, dst, port), model[j].in.check(dst.namespace(), src, dst, port)}
}
func rank(a, b verdict) int {
	switch {
	case a == allow && b == deny:
		return 5
	case a == deny && b == allow:
		return 4
	case a == unknown || b == unknown:
		return 3
	case b == deny:
		return 2
	default:
		return 1
	}
}

// Overlay by namespace/name. Adding a restrictive policy never subtracts the
// permissions of a different policy. Preserve stable ordering for explanations.
func overlay(base, changes []Policy) ([]Policy, error) {
	current := map[string]Policy{}
	for batch, items := range [][]Policy{base, changes} {
		seen := map[string]bool{}
		for _, p := range items {
			id := p.id()
			if seen[id] || p.Metadata.Name == "" || p.Metadata.Namespace == "" {
				return nil, fmt.Errorf("пустое или повторное имя политики %s", id)
			}
			seen[id] = true
			if batch == 1 && string(p.Spec) == "null" {
				delete(current, id)
			} else {
				current[id] = p
			}
		}
	}
	result := make([]Policy, 0, len(current))
	for _, p := range current {
		result = append(result, p)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].id() < result[j].id() })
	return result, nil
}

func validPort(port Port) bool {
	return port.Number > 0 && port.Number <= 65535 && validProtocol(port.Protocol)
}

// Evaluate graph connections first, then sample the rest of the access surface
// on known destination ports. One observation = directed pod pair + L4 port.
func Evaluate(ctx context.Context, q Query) (Report, error) {
	report := Report{Rows: []Row{}, Examples: []Example{}}
	if len(q.Pods) > 5000 || len(q.Policies)+len(q.Changes) > 6000 || len(q.Edges) > 10000 {
		return Report{}, fmt.Errorf("превышен размер модели")
	}
	groups := map[string][]int{}
	targets := make([][]Port, len(q.Pods))
	addPort := func(i int, port Port) {
		port.Name = ""
		for _, prev := range targets[i] {
			if prev == port {
				return
			}
		}
		targets[i] = append(targets[i], port)
	}
	for i, p := range q.Pods {
		if p.Name == "" || p.namespace() == "" || strings.Count(p.Node, "/") != 2 {
			return Report{}, fmt.Errorf("проверьте имя и узел пода")
		}
		groups[p.Node] = append(groups[p.Node], i)
		// A probe may address one replica, even if the workload graph is too large.
		if q.Probe != nil && q.Snapshot != "" {
			id := p.namespace() + "/Pod/" + p.Name
			if id != p.Node {
				groups[id] = []int{i}
			}
		}
		for _, port := range p.Ports {
			if !validPort(port) {
				return Report{}, fmt.Errorf("некорректный порт пода %s", p.Name)
			}
			addPort(i, port)
		}
	}
	current, err := overlay(q.Policies, nil)
	if err != nil {
		return Report{}, err
	}
	before, err := compile(ctx, q.Pods, current)
	if err != nil {
		return Report{}, err
	}
	after := before
	if len(q.Changes) > 0 {
		proposed, err := overlay(current, q.Changes)
		if err != nil {
			return Report{}, err
		}
		after, err = compile(ctx, q.Pods, proposed)
		if err != nil {
			return Report{}, err
		}
	}
	if q.Probe != nil {
		q.Edges = []topology.Edge{*q.Probe}
	}
	seen := map[topology.Edge]bool{}
	checks := 0
	evaluate := func(i, j int, port Port) (pair, pair) {
		checks++
		a := check(before, q.Pods, i, j, port)
		if len(q.Changes) == 0 {
			return a, a
		}
		return a, check(after, q.Pods, i, j, port)
	}
	example := func(i, j int, port Port, a, b pair) Example {
		id := func(p Pod) string { return p.namespace() + "/" + p.Name }
		return Example{id(q.Pods[i]), id(q.Pods[j]), port.Number, port.Protocol, a.explain(), b.explain()}
	}
	for _, e := range q.Edges {
		e.Origin = ""
		if seen[e] {
			continue
		}
		seen[e] = true
		port := Port{Number: e.Port, Protocol: e.Protocol}
		if !validPort(port) || e.From == "" || e.To == "" {
			return Report{}, fmt.Errorf("проверьте узлы, порт и протокол")
		}
		row := Row{Edge: e}
		best := 0
		for _, j := range groups[e.To] {
			addPort(j, port)
			for _, i := range groups[e.From] {
				if checks >= 2000000 {
					return Report{}, fmt.Errorf("более двух миллионов проверок связей, выберите конкретную пару")
				}
				if ctx.Err() != nil {
					return Report{}, ctx.Err()
				}
				a, b := evaluate(i, j, port)
				row.add(a.result(), b.result())
				report.Dependencies.add(a.result(), b.result())
				if priority := rank(a.result(), b.result()); priority > best {
					sample := example(i, j, port, a, b)
					row.Example = &sample
					best = priority
				}
			}
		}
		if best == 0 {
			report.Missing++
		}
		report.Rows = append(report.Rows, row)
	}
	if q.Probe != nil {
		return report, nil
	}
	var unchanged []Example
	// Never materialize the full Cartesian product in memory.
	n := 0
	for j, ports := range targets {
		for _, port := range ports {
			for i, src := range q.Pods {
				if i == j {
					continue
				}
				n++
				if n > 500000 {
					report.Truncated = true
					break
				}
				if ctx.Err() != nil {
					return Report{}, ctx.Err()
				}
				if seen[topology.Edge{From: src.Node, To: q.Pods[j].Node, Port: port.Number, Protocol: port.Protocol}] {
					continue
				}
				a, b := evaluate(i, j, port)
				report.Other.add(a.result(), b.result())
				if a.result() != b.result() && len(report.Examples) < 40 {
					report.Examples = append(report.Examples, example(i, j, port, a, b))
				} else if a.result() == allow && b.result() == allow && len(unchanged) < 10 {
					unchanged = append(unchanged, example(i, j, port, a, b))
				}
			}
			if report.Truncated {
				break
			}
		}
		if report.Truncated {
			break
		}
	}
	report.Examples = append(report.Examples, unchanged...)
	return report, nil
}
