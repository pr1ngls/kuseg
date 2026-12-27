package main

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"time"

	"kuseg/internal/cluster"
	"kuseg/internal/reach"
)

// Keep replica labels server-side. The model identifier grants no access to
// client-go, kubeconfig or write plans. Snapshots are immutable after add.
type inventory struct {
	mu    sync.Mutex
	slots [8]struct {
		id        string
		until     time.Time
		pods      []reach.Pod
		selection cluster.Selection
	}
	next int
}

func (m *inventory) add(selection cluster.Selection, pods []reach.Pod) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	slot := &m.slots[m.next]
	m.next = (m.next + 1) % len(m.slots)
	slot.selection = selection
	slot.id, slot.pods, slot.until = rand.Text(), pods, time.Now().Add(time.Hour)
	return slot.id
}

func (m *inventory) lookup(id string) (cluster.Selection, []reach.Pod, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.slots {
		s := &m.slots[i]
		if s.id == id && time.Now().Before(s.until) {
			return s.selection, s.pods, nil
		}
	}
	return cluster.Selection{}, nil, errors.New("Снимок недоступен. Повторно загрузите его в разделе Kubernetes.")
}

func (m *inventory) evaluate(ctx context.Context, q reach.Query) (reach.Report, error) {
	if q.Snapshot != "" {
		if q.Pods != nil {
			return reach.Report{}, errors.New("Укажите один источник подов.")
		}
		_, pods, err := m.lookup(q.Snapshot)
		if err != nil {
			return reach.Report{}, err
		}
		q.Pods = pods
	}
	return reach.Evaluate(ctx, q)
}
