package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"kuseg/internal/cluster"
	"kuseg/internal/reach"
	"kuseg/internal/traffic"
)

type trafficService struct {
	models    *inventory
	reader    cluster.Reader
	directory string
	stats     bool
}
type trafficQuery struct {
	Snapshot string  `json:"snapshot"`
	Log      *string `json:"log,omitempty"`
}
type trafficResult struct {
	traffic.Report
	Counters []cluster.Counter `json:"counters,omitempty"`
	Warnings []string          `json:"warnings,omitempty"`
}

func (s trafficService) sample(ctx context.Context, q trafficQuery) (trafficResult, error) {
	selection, pods, err := s.models.lookup(q.Snapshot)
	if err != nil {
		return trafficResult{}, err
	}
	var result trafficResult
	if q.Log != nil {
		if len(*q.Log) > 8<<20 {
			return result, errors.New("Журнал больше 8 МиБ.")
		}
		result.Report, err = traffic.Hubble([]byte(*q.Log), selection.Namespace, pods)
		return result, err
	}
	if s.stats {
		result.Counters, result.Warnings = s.reader.NetworkStats(ctx, selection, pods)
	} else {
		result.Warnings = append(result.Warnings, "Счётчики kubelet отключены на сервере.")
	}
	report, err := s.readConnections(selection, pods)
	if err != nil {
		result.Warnings = append(result.Warnings, err.Error())
	} else if report != nil {
		result.Report = *report
		return result, nil
	}
	result.Warnings = append(result.Warnings, "Нет снимка conntrack для этого пространства. Можно загрузить журнал Hubble.")
	result.Report = traffic.Report{Source: "none", Flows: []traffic.Flow{}}
	return result, nil
}

func (s trafficService) readConnections(selection cluster.Selection, pods []reach.Pod) (*traffic.Report, error) {
	if s.directory == "" {
		return nil, nil
	}
	path := filepath.Join(s.directory, selection.Namespace+".json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	report, err := traffic.Conntrack(data, selection.Context, selection.Namespace, pods)
	if err != nil {
		return nil, err
	}
	return &report, nil
}

// Optional initial overlay uses only the local file. Loading the graph must
// neither require node proxy permissions nor wait for a kubelet stats request.
func (s trafficService) initial(selection cluster.Selection, pods []reach.Pod) *traffic.Report {
	report, _ := s.readConnections(selection, pods)
	if report == nil || report.Last == nil || time.Since(*report.Last).Abs() > time.Minute {
		return nil
	}
	return report
}
