package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"kuseg/internal/cluster"
	"kuseg/internal/traffic"
)

func registerCluster(mux *http.ServeMux) {
	token := ""
	if path := os.Getenv("KUSEG_WRITE_TOKEN_FILE"); path != "" {
		if data, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(data))) >= 32 {
			token = strings.TrimSpace(string(data))
		}
	}
	models := &inventory{}
	mux.Handle("POST /api/reachability", clusterRequest(models.evaluate))
	reader := cluster.Reader{OnlyContext: os.Getenv("KUSEG_CONTEXT"), LoopbackTarget: os.Getenv("KUSEG_LOOPBACK_TARGET")}
	mux.Handle("POST /api/cluster/contexts", clusterRequest(func(_ context.Context, _ cluster.Selection) (any, error) {
		return reader.Contexts()
	}))
	mux.Handle("POST /api/cluster/namespaces", clusterRequest(func(ctx context.Context, s cluster.Selection) (any, error) {
		return reader.Namespaces(ctx, s.Context)
	}))
	trafficAPI := trafficService{models: models, reader: reader, directory: os.Getenv("KUSEG_TRAFFIC_DIR"), stats: os.Getenv("KUSEG_NODE_STATS") == "1"}
	mux.Handle("POST /api/cluster/snapshot", clusterRequest(func(ctx context.Context, s cluster.Selection) (any, error) {
		snapshot, err := reader.Snapshot(ctx, s)
		if err != nil {
			return nil, err
		}
		snapshot.ModelID = models.add(s, snapshot.Endpoints)
		snapshot.CanWrite = token != ""
		return struct {
			cluster.Snapshot
			Observations *traffic.Report `json:"observations,omitempty"`
		}{snapshot, trafficAPI.initial(s, snapshot.Endpoints)}, nil
	}))
	mux.Handle("POST /api/traffic", clusterRequest(trafficAPI.sample))
	changes := cluster.NewChanges(reader)
	mux.Handle("POST /api/cluster/plan", writeRequest(token, changes.Prepare))
	mux.Handle("POST /api/cluster/confirm", writeRequest(token, changes.Confirm))
	mux.Handle("POST /api/cluster/rollback", writeRequest(token, func(ctx context.Context, req struct {
		ID string `json:"id"`
	}) (cluster.Plan, error) {
		return changes.RollbackPlan(ctx, req.ID)
	}))
}

func writeRequest[T, R any](token string, operation func(context.Context, T) (R, error)) http.Handler {
	next := clusterRequest(operation)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token == "" || subtle.ConstantTimeCompare([]byte("Bearer "+token), []byte(r.Header.Get("Authorization"))) != 1 {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]string{"error": "Запись отключена или неверный ключ KuSeg."})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// The local UI uses same-origin JSON POSTs, even for read-only operations.
// Reject cross-site forms, DNS rebinding hosts and arbitrary connection options.
func clusterRequest[T, R any](operation func(context.Context, T) (R, error)) http.Handler {
	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		reject := func(code int, msg string) {
			w.WriteHeader(code)
			json.NewEncoder(w).Encode(map[string]string{"error": msg})
		}
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != "localhost" && !net.ParseIP(host).IsLoopback() {
			reject(http.StatusForbidden, "Откройте KuSeg через localhost или 127.0.0.1.")
			return
		}
		if media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); media != "application/json" {
			reject(http.StatusUnsupportedMediaType, "Требуется JSON.")
			return
		}
		limit := int64(1 << 20)
		if r.URL.Path == "/api/traffic" {
			limit = 12 << 20
		}
		if r.URL.Path == "/api/reachability" {
			limit = 4 << 20
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
		decoder.DisallowUnknownFields()
		var s *T
		if decoder.Decode(&s) != nil || s == nil || decoder.Decode(new(any)) != io.EOF {
			reject(http.StatusBadRequest, "Проверьте параметры запроса.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		output, err := operation(ctx, *s)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			if r.URL.Path == "/api/reachability" {
				reject(http.StatusGatewayTimeout, "Превышено время расчёта модели.")
				return
			}
			reject(http.StatusGatewayTimeout, "Истекло время ожидания Kubernetes API. Перед повтором обновите снимок.")
			return
		}
		if err != nil {
			reject(http.StatusBadRequest, err.Error())
			return
		}
		json.NewEncoder(w).Encode(output)
	}))
}
