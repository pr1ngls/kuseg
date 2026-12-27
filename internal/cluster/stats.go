package cluster

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
	"kuseg/internal/reach"
)

type Counter struct {
	Pod string    `json:"pod"`
	At  time.Time `json:"at"`
	RX  uint64    `json:"rx"`
	TX  uint64    `json:"tx"`
}

// Only the fixed read-only Summary API route is reachable. The node names and
// pod UIDs come from a server-side snapshot, never a browser request.
func (c *connection) counters(ctx context.Context, node, namespace string, expected map[string]string) ([]Counter, error) {
	if len(validation.IsDNS1123Subdomain(node)) != 0 {
		return nil, fmt.Errorf("некорректное имя узла")
	}
	path := strings.TrimRight(c.conf.Host, "/") + "/api/v1/nodes/" + node + "/proxy/stats/summary"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, fmt.Errorf("ошибка параметров kubelet")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("нет ответа kubelet")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kubelet HTTP %d", resp.StatusCode)
	}
	var summary struct {
		Pods []struct {
			PodRef  struct{ Name, Namespace, UID string }
			Network *struct {
				Time             time.Time
				RxBytes, TxBytes *uint64
			}
		}
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&summary) != nil {
		return nil, fmt.Errorf("ошибка чтения статистики kubelet")
	}
	var result []Counter
	for _, p := range summary.Pods {
		ref, n := p.PodRef, p.Network
		if ref.Namespace != namespace || ref.UID == "" || expected[ref.Name] != ref.UID || n == nil || n.Time.IsZero() || n.RxBytes == nil || n.TxBytes == nil {
			continue
		}
		result = append(result, Counter{ref.Name, n.Time, *n.RxBytes, *n.TxBytes})
	}
	return result, nil
}

func (r Reader) NetworkStats(ctx context.Context, s Selection, pods []reach.Pod) ([]Counter, []string) {
	byNode := map[string]map[string]string{}
	for _, p := range pods {
		if p.Host == "" || p.UID == "" {
			continue
		}
		if byNode[p.Host] == nil {
			byNode[p.Host] = map[string]string{}
		}
		byNode[p.Host][p.Name] = p.UID
	}
	if len(byNode) > 64 {
		return nil, []string{"Счётчики недоступны для снимка более чем с 64 узлами."}
	}
	client, err := r.connection(s.Context)
	if err != nil {
		return nil, []string{err.Error()}
	}
	var mu sync.Mutex
	var out []Counter
	var warnings []string
	var wg sync.WaitGroup
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tasks := make(chan string, len(byNode))
	for node := range byNode {
		tasks <- node
	}
	close(tasks)
	for range min(4, len(byNode)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for node := range tasks {
				samples, err := client.counters(ctx, node, s.Namespace, byNode[node])
				mu.Lock()
				if err != nil {
					warnings = append(warnings, node+" · "+err.Error())
				}
				out = append(out, samples...)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return out[i].Pod < out[j].Pod })
	if len(out) < len(pods) {
		warnings = append(warnings, fmt.Sprintf("Нет счётчиков для %d подов. Проверьте актуальность снимка.", len(pods)-len(out)))
	}
	return out, warnings
}
