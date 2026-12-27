package cluster

import (
	"context"
	"crypto/rand"
	"errors"
	"reflect"
	"strings"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
)

const managed = "app.kubernetes.io/managed-by"

type Proposal struct {
	Selection
	Name      string         `json:"name"`
	Version   string         `json:"version"`
	Generated bool           `json:"generated"`
	Spec      map[string]any `json:"spec"`
}
type Plan struct {
	Selection
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Action  string    `json:"action"`
	Before  any       `json:"before"`
	After   any       `json:"after"`
	Expires time.Time `json:"expires"`
}
type Approval struct {
	ID        string `json:"id"`
	Namespace string `json:"namespace"`
	Approved  bool   `json:"approved"`
}
type Receipt struct {
	Undo    string     `json:"undo,omitempty"`
	Expires *time.Time `json:"expires,omitempty"`
	Version string     `json:"version,omitempty"`
	Spec    any        `json:"spec,omitempty"`
}

type change struct {
	Plan
	// Pin the original TLS client and namespace for confirmation and rollback.
	api              dynamic.ResourceInterface
	current, desired *unstructured.Unstructured
	undoID           string
}
type Changes struct {
	reader  Reader
	mu      sync.Mutex
	pending map[string]*change
	history map[string]*change
}

func NewChanges(reader Reader) *Changes {
	return &Changes{reader: reader, pending: map[string]*change{}, history: map[string]*change{}}
}

var stale = errors.New("Политика изменилась или была удалена. Загрузите новый снимок.")
var expired = errors.New("План недоступен, уже использован или истёк. Повторите проверку.")

func writeError(err error) error {
	switch {
	case apierrors.IsForbidden(err):
		return errors.New("Kubernetes запретил операцию. Проверьте права RBAC на NetworkPolicy.")
	case apierrors.IsConflict(err) || apierrors.IsAlreadyExists(err) || apierrors.IsNotFound(err):
		return stale
	case apierrors.IsInvalid(err) || apierrors.IsBadRequest(err):
		return errors.New("Kubernetes отклонил параметры NetworkPolicy. Проверьте spec и поддержку dry-run.")
	default:
		return errors.New("Не получено подтверждение от Kubernetes API. Перед повтором проверьте состояние в новом снимке.")
	}
}

func (m *Changes) Prepare(ctx context.Context, p Proposal) (Plan, error) {
	if len(validation.IsDNS1123Label(p.Namespace)) != 0 || len(validation.IsDNS1123Subdomain(p.Name)) != 0 || p.Spec["podSelector"] == nil {
		return Plan{}, errors.New("Проверьте имя политики, namespace и обязательный spec.podSelector.")
	}
	client, err := m.reader.client(p.Context)
	if err != nil {
		return Plan{}, err
	}
	api := client.Resource(schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "networkpolicies"}).Namespace(p.Namespace)
	current, err := api.Get(ctx, p.Name, metav1.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return Plan{}, writeError(err)
	}
	c := &change{api: api, Plan: Plan{Selection: p.Selection, Name: p.Name}}
	if apierrors.IsNotFound(err) {
		if p.Version != "" || !p.Generated || !strings.HasPrefix(p.Name, "kuseg-") {
			return Plan{}, stale
		}
		c.Action = "create"
		c.desired = &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy",
			"metadata": map[string]any{"name": p.Name, "namespace": p.Namespace, "labels": map[string]any{managed: "kuseg"}},
		}}
	} else {
		if current.GetDeletionTimestamp() != nil || current.GetResourceVersion() != p.Version || p.Version == "" || current.GetUID() == "" {
			return Plan{}, stale
		}
		if p.Generated && current.GetLabels()[managed] != "kuseg" {
			return Plan{}, errors.New("Имя занято политикой, которой KuSeg не управляет. Откройте её отдельно в списке политик.")
		}
		c.Action = "update"
		c.current = current
		c.Before = current.Object["spec"]
		c.desired = current.DeepCopy()
	}
	c.desired.Object["spec"] = p.Spec
	return m.stage(ctx, c)
}

// Only the server retains the actual request. Approval never accepts a new
// target, manifest or Kubernetes API path.
func (m *Changes) stage(ctx context.Context, c *change) (Plan, error) {
	if c.desired != nil {
		preview, err := c.send(ctx, []string{metav1.DryRunAll})
		if err != nil {
			return Plan{}, writeError(err)
		}
		c.After = preview.Object["spec"]
		if c.Before != nil && reflect.DeepEqual(c.Before, c.After) {
			return Plan{}, errors.New("После проверки spec совпадает с текущей политикой. Изменений нет.")
		}
		if c.After == nil {
			return Plan{}, errors.New("Kubernetes не вернул spec при проверке.")
		}
	}
	c.ID = rand.Text()
	c.Expires = time.Now().Add(5 * time.Minute)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune()
	if len(m.pending) >= 64 {
		return Plan{}, errors.New("Слишком много открытых планов. Повторите через пять минут.")
	}
	m.pending[c.ID] = c
	return c.Plan, nil
}

func (c *change) send(ctx context.Context, dry []string) (*unstructured.Unstructured, error) {
	if c.desired == nil {
		uid, rv := c.current.GetUID(), c.current.GetResourceVersion()
		return nil, c.api.Delete(ctx, c.Name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &rv}})
	}
	if c.current == nil {
		return c.api.Create(ctx, c.desired, metav1.CreateOptions{DryRun: dry, FieldValidation: metav1.FieldValidationStrict})
	}
	return c.api.Update(ctx, c.desired, metav1.UpdateOptions{DryRun: dry, FieldValidation: metav1.FieldValidationStrict})
}

func (m *Changes) prune() {
	now := time.Now()
	for _, entries := range []map[string]*change{m.pending, m.history} {
		for id, c := range entries {
			if !now.Before(c.Expires) {
				delete(entries, id)
			}
		}
	}
}

func (m *Changes) Confirm(ctx context.Context, a Approval) (Receipt, error) {
	m.mu.Lock()
	m.prune()
	c := m.pending[a.ID]
	if c == nil || c.undoID != "" && m.history[c.undoID] == nil {
		m.mu.Unlock()
		return Receipt{}, expired
	}
	if !a.Approved || a.Namespace != c.Namespace {
		m.mu.Unlock()
		return Receipt{}, errors.New("Подтвердите операцию и введите точное имя пространства имён.")
	}
	// Consume the plan before any I/O. Even simultaneous submissions cannot
	// write twice. Kubernetes checks resourceVersion atomically on update.
	delete(m.pending, a.ID)
	m.mu.Unlock()

	written, err := c.send(ctx, nil)
	if err != nil {
		return Receipt{}, writeError(err)
	}
	var result Receipt
	if written != nil {
		result.Version = written.GetResourceVersion()
		result.Spec = written.Object["spec"]
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if c.undoID != "" {
		delete(m.history, c.undoID)
		return result, nil
	}
	// Store only the information required to reverse this precise revision.
	if written.GetUID() == "" || result.Version == "" {
		return Receipt{}, errors.New("Нет версии сохранённой политики. Проверьте её в новом снимке.")
	}
	reverse := &change{
		api: c.api, current: written,
		Plan: Plan{Selection: c.Selection, Name: c.Name, Before: result.Spec, Expires: time.Now().Add(30 * time.Minute)},
	}
	if c.current == nil {
		reverse.Action = "delete"
	} else {
		reverse.Action = "restore"
		reverse.desired = written.DeepCopy()
		reverse.desired.Object["spec"] = c.Before
	}
	result.Undo = rand.Text()
	result.Expires = &reverse.Expires
	m.history[result.Undo] = reverse
	return result, nil
}

func (m *Changes) RollbackPlan(ctx context.Context, id string) (Plan, error) {
	m.mu.Lock()
	m.prune()
	stored := m.history[id]
	if stored == nil {
		m.mu.Unlock()
		return Plan{}, expired
	}
	c := *stored
	m.mu.Unlock()
	now, err := c.api.Get(ctx, c.Name, metav1.GetOptions{})
	if err != nil {
		return Plan{}, writeError(err)
	}
	if now.GetDeletionTimestamp() != nil || now.GetUID() != c.current.GetUID() || now.GetResourceVersion() != c.current.GetResourceVersion() {
		return Plan{}, stale
	}
	c.undoID = id
	return m.stage(ctx, &c)
}
