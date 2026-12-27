package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
	"kuseg/internal/reach"
	"kuseg/internal/review"
	"kuseg/internal/topology"
)

type Selection struct {
	Context   string `json:"context"`
	Namespace string `json:"namespace"`
}
type Blocked struct {
	Edge    topology.Edge  `json:"edge"`
	Example *reach.Example `json:"example,omitempty"`
}
type Snapshot struct {
	topology.ImportResult
	ModelID   string           `json:"modelId"`
	Endpoints []reach.Pod      `json:"-"`
	CanWrite  bool             `json:"canWrite"`
	Policies  []map[string]any `json:"policies"`
	Review    review.Report    `json:"review"`
	Blocked   []Blocked        `json:"blocked,omitempty"`
}

type resource struct {
	group, version, plural, kind string
}

// Fixed resource paths. No discovery, watch, Secret access or write verbs.
var resources = []resource{
	{"apps", "v1", "deployments", "Deployment"},
	{"apps", "v1", "statefulsets", "StatefulSet"},
	{"apps", "v1", "daemonsets", "DaemonSet"},
	{"batch", "v1", "jobs", "Job"},
	{"apps", "v1", "replicasets", "ReplicaSet"},
	{"", "v1", "pods", "Pod"},
	{"", "v1", "services", "Service"},
	{"networking.k8s.io", "v1", "networkpolicies", "NetworkPolicy"},
}

func list(ctx context.Context, client dynamic.Interface, ns string, r resource, visit func(*unstructured.Unstructured)) error {
	api := client.Resource(schema.GroupVersionResource{Group: r.group, Version: r.version, Resource: r.plural}).Namespace(ns)
	opts := metav1.ListOptions{Limit: 200}
	for pages := 0; pages < 25; pages++ {
		page, err := api.List(ctx, opts)
		if err != nil {
			switch {
			case apierrors.IsForbidden(err):
				return fmt.Errorf("Нет права list для %s. Проверьте RBAC.", r.plural)
			case apierrors.IsUnauthorized(err):
				return errors.New("Kubernetes отклонил учётные данные.")
			case apierrors.IsNotFound(err):
				return fmt.Errorf("Не найден ресурс %s или пространство имён.", r.plural)
			case ctx.Err() != nil || apierrors.IsTimeout(err):
				return errors.New("Истекло время ожидания Kubernetes API.")
			default:
				return fmt.Errorf("Не удалось прочитать %s. Проверьте доступность API и сертификат.", r.plural)
			}
		}
		for i := range page.Items {
			visit(&page.Items[i])
		}
		opts.Continue = page.GetContinue()
		if opts.Continue == "" {
			return nil
		}
	}
	return fmt.Errorf("Слишком много объектов %s для одного снимка.", r.plural)
}

func (r Reader) Namespaces(ctx context.Context, name string) ([]string, error) {
	client, err := r.client(name)
	if err != nil {
		return nil, err
	}
	names := []string{}
	err = list(ctx, client, "", resource{"", "v1", "namespaces", "Namespace"}, func(item *unstructured.Unstructured) {
		names = append(names, item.GetName())
	})
	sort.Strings(names)
	return names, err
}

func (r Reader) Snapshot(ctx context.Context, s Selection) (Snapshot, error) {
	if len(validation.IsDNS1123Label(s.Namespace)) != 0 {
		return Snapshot{}, errors.New("Укажите одно корректное пространство имён.")
	}
	client, err := r.client(s.Context)
	if err != nil {
		return Snapshot{}, err
	}
	return readSnapshot(ctx, client, s.Namespace)
}

// Process controllers before children. Remember even the skipped ReplicaSet UID
// so its Pods are not shown again alongside their Deployment.
func readSnapshot(ctx context.Context, client dynamic.Interface, ns string) (Snapshot, error) {
	result := Snapshot{Policies: []map[string]any{}}
	var docs []json.RawMessage
	known := map[types.UID]string{}
	var pods []review.Pod
	excluded := 0
	skipped, workloads := 0, 0
	for _, res := range resources {
		err := list(ctx, client, ns, res, func(item *unstructured.Unstructured) {
			metadata := map[string]any{"name": item.GetName(), "namespace": ns}
			obj := map[string]any{"kind": res.kind, "metadata": metadata, "spec": item.Object["spec"]}
			switch res.kind {
			case "NetworkPolicy":
				metadata["resourceVersion"] = item.GetResourceVersion()
				obj["apiVersion"] = "networking.k8s.io/v1"
				result.Policies = append(result.Policies, obj)
				return
			case "Service":
			default:
				node := ns + "/" + res.kind + "/" + item.GetName()
				parent := ""
				if owner := metav1.GetControllerOf(item); owner != nil {
					parent = known[owner.UID]
					if parent != "" {
						node = parent
					}
				}
				if id := item.GetUID(); id != "" {
					known[id] = node
				}
				// Inspect actual replica labels before collapsing to graph nodes.
				if res.kind == "Pod" {
					phase, _, _ := unstructured.NestedString(item.Object, "status", "phase")
					host, _, _ := unstructured.NestedBool(item.Object, "spec", "hostNetwork")
					if host || phase == "Succeeded" || phase == "Failed" {
						excluded++
					} else {
						labels := item.GetLabels()
						pods = append(pods, review.Pod{Name: item.GetName(), Node: node, Labels: labels})
						hostName, _, _ := unstructured.NestedString(item.Object, "spec", "nodeName")
						result.Endpoints = append(result.Endpoints, reach.Pod{Host: hostName, UID: string(item.GetUID()), Created: item.GetCreationTimestamp().Time, Name: item.GetName(), Node: node, Labels: labels, Ports: podPorts(item), IPs: podIPs(item)})
					}
				}
				if parent != "" {
					return
				}
				pod := item.Object
				if res.kind == "Pod" {
					metadata["labels"] = item.GetLabels()
				} else {
					pod, _, _ = unstructured.NestedMap(item.Object, "spec", "template")
				}
				host, _, _ := unstructured.NestedBool(pod, "spec", "hostNetwork")
				if host {
					skipped++
					return
				}
				workloads++
			}
			// Only the derived graph leaves the server. Reuse YAML import semantics.
			if workloads <= 500 {
				doc, _ := json.Marshal(obj)
				docs = append(docs, doc)
			}
		})
		if err != nil {
			return Snapshot{}, err
		}

	}
	result.Nodes = []topology.Node{}
	result.Edges = []topology.Edge{}
	result.Warnings = []string{}
	if workloads > 500 {
		result.Warnings = append(result.Warnings, "Более 500 узлов. Доступны рекомендации и политики без графа.")
	} else if workloads > 0 {
		imported, err := topology.Import(docs)
		if err != nil {
			result.Warnings = append(result.Warnings, "Граф не построен. Проверьте метки, порты и размер графа. Проверка политик выполнена отдельно.")
		} else {
			result.ImportResult = imported
		}
	}
	sort.Slice(result.Endpoints, func(i, j int) bool { return result.Endpoints[i].Name < result.Endpoints[j].Name })
	result.Review = review.Analyze(pods, result.Policies, result.Graph)
	result.Review.Excluded = excluded
	result.Blocked = blocked(ctx, result.Endpoints, result.Policies, result.Edges)
	for i := range result.Edges {
		result.Edges[i].Origin = "cluster"
	}
	if skipped > 0 {
		result.Warnings = append(result.Warnings, fmt.Sprintf("Пропущены ресурсы с hostNetwork (%d).", skipped))
	}
	result.Warnings = append(result.Warnings, "Снимок ограничен одним пространством имён. Внешние зависимости и действующие правила не входят в расчёт графа.")
	return result, nil
}

func podIPs(item *unstructured.Unstructured) []string {
	raw, _, _ := unstructured.NestedSlice(item.Object, "status", "podIPs")
	var result []string
	for _, entry := range raw {
		item, _ := entry.(map[string]any)
		if ip, ok := item["ip"].(string); ok && ip != "" {
			result = append(result, ip)
		}
	}
	return result
}

// Report configured dependencies that no replica pair can reach under the
// current policies. A failed connection usually leaves no conntrack entry.
func blocked(ctx context.Context, pods []reach.Pod, policies []map[string]any, edges []topology.Edge) []Blocked {
	if len(pods) == 0 || len(edges) == 0 {
		return nil
	}
	list := make([]reach.Policy, 0, len(policies))
	for _, raw := range policies {
		data, err := json.Marshal(raw)
		if err != nil {
			return nil
		}
		var p reach.Policy
		if json.Unmarshal(data, &p) != nil || len(p.Spec) == 0 {
			return nil
		}
		list = append(list, p)
	}
	report, err := reach.Evaluate(ctx, reach.Query{Pods: pods, Policies: list, Edges: edges})
	if err != nil {
		return nil
	}
	var result []Blocked
	for _, row := range report.Rows {
		if row.Before.Allowed == 0 && row.Before.Denied > 0 {
			result = append(result, Blocked{Edge: row.Edge, Example: row.Example})
		}
	}
	return result
}

// Extract only declared container ports. Never retain entire pod specs in the model.
func podPorts(item *unstructured.Unstructured) []reach.Port {
	var result []reach.Port
	containers, _, _ := unstructured.NestedSlice(item.Object, "spec", "containers")
	for _, container := range containers {
		c, _ := container.(map[string]any)
		ports, _ := c["ports"].([]any)
		for _, raw := range ports {
			p, _ := raw.(map[string]any)
			name, _ := p["name"].(string)
			number, _ := p["containerPort"].(int64)
			protocol, _ := p["protocol"].(string)
			if protocol == "" {
				protocol = "TCP"
			}
			result = append(result, reach.Port{Name: name, Number: int(number), Protocol: protocol})
		}
	}
	return result
}
