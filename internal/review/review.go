// Package review checks standard NetworkPolicy objects against the actual pod
// labels in one namespace. Findings describe policy scope, not live traffic.
package review

import (
	"encoding/json"
	"sort"

	networking "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	"kuseg/internal/topology"
)

// Pod keeps labels on the server. Node links a replica to its graph workload.
type Pod struct {
	Name   string     `json:"name"`
	Node   string     `json:"node"`
	Labels labels.Set `json:"-"`
}

type Report struct {
	Pods       []Pod     `json:"pods"`
	Excluded   int       `json:"excluded"`
	Findings   []Finding `json:"findings"`
	Incomplete bool      `json:"incomplete"`
}

type Finding struct {
	Direction string `json:"direction"`
	Policy    string `json:"policy,omitempty"`
	High      bool   `json:"high"`
	// Bit i marks Report.Pods[i]. JSON encodes the bytes in base64.
	// This keeps all replicas searchable even for many overlapping policies.
	Mask   []byte  `json:"mask"`
	Count  int     `json:"count"`
	Rules  []Rule  `json:"rules,omitempty"`
	Drafts []Draft `json:"drafts,omitempty"`
}

type Rule struct {
	Index int    `json:"index"`
	Peers string `json:"peers,omitempty"`
	Ports string `json:"ports,omitempty"`
}
type Draft struct {
	Node   string         `json:"node"`
	Policy map[string]any `json:"policy"`
}

const (
	ingress = "ingress"
	egress  = "egress"
)

func Analyze(pods []Pod, policies []map[string]any, graph topology.Graph) Report {
	sort.Slice(pods, func(i, j int) bool { return pods[i].Name < pods[j].Name })
	result := Report{Pods: pods, Findings: []Finding{}}
	if result.Pods == nil {
		result.Pods = []Pod{}
	}
	covered := map[string][]bool{ingress: make([]bool, len(pods)), egress: make([]bool, len(pods))}
	for _, raw := range policies {
		var policy networking.NetworkPolicy
		data, err := json.Marshal(raw)
		if err != nil || json.Unmarshal(data, &policy) != nil || raw["spec"] == nil {
			result.Incomplete = true
			continue
		}
		spec := policy.Spec
		selector, err := metav1.LabelSelectorAsSelector(&spec.PodSelector)
		if err != nil {
			result.Incomplete = true
			continue
		}
		// With omitted policyTypes Kubernetes defaults to Ingress, plus Egress
		// if egress rules are present. An empty rule list grants nothing.
		in, out := len(spec.PolicyTypes) == 0, len(spec.PolicyTypes) == 0 && len(spec.Egress) > 0
		for _, kind := range spec.PolicyTypes {
			switch kind {
			case networking.PolicyTypeIngress:
				in = true
			case networking.PolicyTypeEgress:
				out = true
			default:
				result.Incomplete = true
			}
		}
		var selected []int
		for i, pod := range pods {
			if !selector.Matches(pod.Labels) {
				continue
			}
			selected = append(selected, i)
			if in {
				covered[ingress][i] = true
			}
			if out {
				covered[egress][i] = true
			}
		}
		if len(selected) == 0 {
			continue
		}
		// A second restrictive policy cannot cancel a broad allow rule.
		if in {
			f := Finding{Direction: ingress, Policy: policy.Name}
			for i, r := range spec.Ingress {
				f.check(i, r.From, r.Ports)
			}
			result.add(f, selected)
		}
		if out {
			f := Finding{Direction: egress, Policy: policy.Name}
			for i, r := range spec.Egress {
				f.check(i, r.To, r.Ports)
			}
			result.add(f, selected)
		}
	}
	// Never conclude that a pod has no policy when a selector was unreadable.
	if !result.Incomplete {
		for _, dir := range []string{ingress, egress} {
			f := Finding{Direction: dir, High: true}
			for i, yes := range covered[dir] {
				if !yes {
					f.mark(i)
				}
			}
			if f.Count > 0 {
				result.Findings = append(result.Findings, f)
			}
		}
		result.propose(graph, covered)
	}
	sort.SliceStable(result.Findings, func(i, j int) bool {
		a, b := result.Findings[i], result.Findings[j]
		if a.High != b.High {
			return a.High
		}
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if a.Policy != b.Policy {
			return a.Policy < b.Policy
		}
		return a.Direction < b.Direction
	})
	return result
}

func (f *Finding) mark(i int) {
	for len(f.Mask) <= i/8 {
		f.Mask = append(f.Mask, 0)
	}
	f.Mask[i/8] |= 1 << uint(i%8)
	f.Count++
}

func (r *Report) add(f Finding, selected []int) {
	if len(f.Rules) == 0 {
		return
	}
	for _, i := range selected {
		f.mark(i)
	}
	r.Findings = append(r.Findings, f)
}

func (f *Finding) check(index int, peers []networking.NetworkPolicyPeer, ports []networking.NetworkPolicyPort) {
	rule := Rule{Index: index}
	if len(peers) == 0 {
		rule.Peers = "any"
	}
	for _, p := range peers {
		switch {
		case p.IPBlock != nil:
			if p.IPBlock.CIDR == "0.0.0.0/0" || p.IPBlock.CIDR == "::/0" {
				rule.Peers = "cidr"
				if len(p.IPBlock.Except) > 0 {
					rule.Peers = "cidrExcept"
				}
			}
		case p.NamespaceSelector != nil:
			if empty(p.NamespaceSelector) && empty(p.PodSelector) && (rule.Peers == "" || rule.Peers == "local") {
				rule.Peers = "namespaces"
			}
		case p.PodSelector == nil:
			rule.Peers = "any"
		case empty(p.PodSelector) && rule.Peers == "":
			rule.Peers = "local"
		}
		if rule.Peers == "any" || rule.Peers == "cidr" {
			break
		}
	}
	if len(ports) == 0 {
		rule.Ports = "any"
	}
	for _, port := range ports {
		if port.Port == nil {
			rule.Ports = "protocol"
			break
		}
	}
	if rule.Peers != "" || rule.Ports != "" {
		f.Rules = append(f.Rules, rule)
		if rule.Peers != "" && rule.Ports != "" {
			f.High = true
		}
	}
}

func empty(s *metav1.LabelSelector) bool {
	return s == nil || len(s.MatchLabels)+len(s.MatchExpressions) == 0
}
