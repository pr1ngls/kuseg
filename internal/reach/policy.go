// Package reach models direct pod connections under standard NetworkPolicy.
// It does not send packets or assume that a container is listening.
package reach

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"time"

	core "k8s.io/api/core/v1"
	net "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// Ordered truth values allow intersection with min and union with max.
type verdict int

const (
	deny verdict = iota
	unknown
	allow
)

type Port struct {
	Name     string `json:"name,omitempty"`
	Protocol string `json:"protocol"`
	Number   int    `json:"containerPort"`
}
type Pod struct {
	UID     string     `json:"-"`
	Host    string     `json:"-"`
	Created time.Time  `json:"-"`
	Node    string     `json:"node"`
	Name    string     `json:"name"`
	Labels  labels.Set `json:"labels"`
	Ports   []Port     `json:"ports"`
	IPs     []string   `json:"ips,omitempty"`
}

func (p Pod) namespace() string { ns, _, _ := strings.Cut(p.Node, "/"); return ns }

type peer struct {
	pod           labels.Selector
	ns            labels.Selector
	nsUnknown, ip bool
	cidr          netip.Prefix
	except        []netip.Prefix
}
type rule struct {
	peers  []peer
	ports  []net.NetworkPolicyPort
	reason string
}
type direction struct {
	isolator string
	rules    []*rule
}
type endpoint struct{ in, out direction }

func validProtocol(proto string) bool { return proto == "TCP" || proto == "UDP" || proto == "SCTP" }

func compileRule(peers []net.NetworkPolicyPeer, ports []net.NetworkPolicyPort, reason string) (*rule, error) {
	r := &rule{ports: ports, reason: reason}
	for _, p := range ports {
		if p.Protocol != nil && !validProtocol(string(*p.Protocol)) {
			return nil, fmt.Errorf("неверный протокол")
		}
		if p.Port != nil && (p.Port.Type == intstr.Int && (p.Port.IntVal < 1 || p.Port.IntVal > 65535) || p.Port.Type == intstr.String && p.Port.StrVal == "") {
			return nil, fmt.Errorf("неверный порт")
		}
		if p.EndPort != nil && (p.Port == nil || p.Port.Type != intstr.Int || *p.EndPort < p.Port.IntVal || *p.EndPort > 65535) {
			return nil, fmt.Errorf("неверный endPort")
		}
	}
	for _, raw := range peers {
		var p peer
		var err error
		if raw.IPBlock != nil {
			if raw.NamespaceSelector != nil || raw.PodSelector != nil {
				return nil, fmt.Errorf("ipBlock несовместим с селекторами")
			}
			cidr, err := netip.ParsePrefix(raw.IPBlock.CIDR)
			if err != nil {
				return nil, fmt.Errorf("неверный ipBlock.cidr")
			}
			p.cidr = cidr.Masked()
			p.ip = true
			for _, raw := range raw.IPBlock.Except {
				prefix, err := netip.ParsePrefix(raw)
				if err != nil {
					return nil, fmt.Errorf("неверный ipBlock.except")
				}
				p.except = append(p.except, prefix.Masked())
			}
		} else if raw.PodSelector == nil && raw.NamespaceSelector == nil {
			return nil, fmt.Errorf("пустой элемент from/to")
		}
		if raw.PodSelector != nil {
			p.pod, err = meta.LabelSelectorAsSelector(raw.PodSelector)
			if err != nil {
				return nil, err
			}
		}
		if raw.NamespaceSelector != nil {
			// Snapshots don't require read access to Namespace objects. Evaluate the
			// standard name label exactly, retaining uncertainty for other labels.
			if _, err = meta.LabelSelectorAsSelector(raw.NamespaceSelector); err != nil {
				return nil, err
			}
			known := raw.NamespaceSelector.DeepCopy()
			for k := range known.MatchLabels {
				if k != core.LabelMetadataName {
					delete(known.MatchLabels, k)
					p.nsUnknown = true
				}
			}
			known.MatchExpressions = nil
			for _, e := range raw.NamespaceSelector.MatchExpressions {
				if e.Key == core.LabelMetadataName {
					known.MatchExpressions = append(known.MatchExpressions, e)
				} else {
					p.nsUnknown = true
				}
			}
			p.ns, err = meta.LabelSelectorAsSelector(known)
			if err != nil {
				return nil, err
			}
		}
		r.peers = append(r.peers, p)
	}
	return r, nil
}

func (p peer) matchesIP(other Pod) verdict {
	if len(other.IPs) == 0 {
		return unknown
	}
	allowed, denied := false, false
	for _, raw := range other.IPs {
		ip, err := netip.ParseAddr(raw)
		if err != nil {
			return unknown
		}
		inside := p.cidr.Contains(ip)
		for _, prefix := range p.except {
			if prefix.Contains(ip) {
				inside = false
				break
			}
		}
		if inside {
			allowed = true
		} else {
			denied = true
		}
	}
	switch {
	case allowed && !denied:
		return allow
	case denied && !allowed:
		return deny
	default:
		return unknown
	}
}

func (p peer) matches(ns string, other Pod) verdict {
	if p.ip {
		return p.matchesIP(other)
	}
	if p.pod != nil && !p.pod.Matches(other.Labels) {
		return deny
	}
	if p.ns == nil {
		if ns != other.namespace() {
			return deny
		}
	} else if !p.ns.Matches(labels.Set{core.LabelMetadataName: other.namespace()}) {
		return deny
	}
	if p.nsUnknown {
		return unknown
	}
	return allow
}

func matchesPort(ports []net.NetworkPolicyPort, dest Pod, port Port) bool {
	if len(ports) == 0 {
		return true
	}
	for _, p := range ports {
		proto := core.ProtocolTCP
		if p.Protocol != nil {
			proto = *p.Protocol
		}
		if port.Protocol != string(proto) {
			continue
		}
		if p.Port == nil {
			return true
		}
		if p.Port.Type == intstr.String {
			for _, decl := range dest.Ports {
				if decl.Name == p.Port.StrVal && decl.Number == port.Number && decl.Protocol == port.Protocol {
					return true
				}
			}
		} else if port.Number == int(p.Port.IntVal) || p.EndPort != nil && port.Number >= int(p.Port.IntVal) && port.Number <= int(*p.EndPort) {
			return true
		}
	}
	return false
}

type decision struct {
	v      verdict
	reason string
}

func (d direction) check(ns string, other, dest Pod, port Port) decision {
	if d.isolator == "" {
		return decision{allow, "нет изоляции"}
	}
	result := decision{deny, d.isolator}
	for _, r := range d.rules {
		if !matchesPort(r.ports, dest, port) {
			continue
		}
		if len(r.peers) == 0 {
			return decision{allow, r.reason}
		}
		for _, p := range r.peers {
			switch p.matches(ns, other) {
			case allow:
				return decision{allow, r.reason}
			case unknown:
				result = decision{unknown, r.reason}
			}
		}
	}
	return result
}

// A nil spec in the change set means removal. This is purely hypothetical.
type Policy struct {
	Metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"metadata"`
	Spec json.RawMessage `json:"spec"`
}

func (p Policy) id() string { return p.Metadata.Namespace + "/" + p.Metadata.Name }

func compile(ctx context.Context, pods []Pod, list []Policy) ([]endpoint, error) {
	endpoints := make([]endpoint, len(pods))
	budget := 3000000
	for _, policy := range list {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var s net.NetworkPolicySpec
		dec := json.NewDecoder(strings.NewReader(string(policy.Spec)))
		dec.DisallowUnknownFields()
		var fields map[string]any
		if dec.Decode(&s) != nil || json.Unmarshal(policy.Spec, &fields) != nil || fields["podSelector"] == nil {
			return nil, fmt.Errorf("%s: проверьте spec и podSelector", policy.id())
		}
		sel, err := meta.LabelSelectorAsSelector(&s.PodSelector)
		if err != nil {
			return nil, err
		}
		ingress, egress := len(s.PolicyTypes) == 0, len(s.PolicyTypes) == 0 && len(s.Egress) > 0
		for _, k := range s.PolicyTypes {
			switch k {
			case net.PolicyTypeIngress:
				ingress = true
			case net.PolicyTypeEgress:
				egress = true
			default:
				return nil, fmt.Errorf("%s: неверный policyTypes", policy.id())
			}
		}
		if !ingress && len(s.Ingress) > 0 || !egress && len(s.Egress) > 0 {
			return nil, fmt.Errorf("%s: проверьте policyTypes", policy.id())
		}
		var in, out []*rule
		for i, r := range s.Ingress {
			rule, err := compileRule(r.From, r.Ports, fmt.Sprintf("%s ingress[%d]", policy.id(), i))
			if err != nil {
				return nil, err
			}
			in = append(in, rule)
		}
		for i, r := range s.Egress {
			rule, err := compileRule(r.To, r.Ports, fmt.Sprintf("%s egress[%d]", policy.id(), i))
			if err != nil {
				return nil, err
			}
			out = append(out, rule)
		}
		for i, p := range pods {
			if p.namespace() != policy.Metadata.Namespace || !sel.Matches(p.Labels) {
				continue
			}
			budget -= len(in) + len(out) + 1
			if budget < 0 {
				return nil, fmt.Errorf("слишком много совпадений правил и подов")
			}
			if ingress {
				endpoints[i].in.add(policy.id(), in)
			}
			if egress {
				endpoints[i].out.add(policy.id(), out)
			}
		}
	}
	return endpoints, nil
}
func (d *direction) add(id string, rules []*rule) {
	if d.isolator == "" {
		d.isolator = "изоляция " + id + ", нет разрешающего правила"
	}
	d.rules = append(d.rules, rules...)
}
