package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"kuseg/internal/topology"
)

func endpoint[T any](run func(T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		d := json.NewDecoder(r.Body)
		var input T
		var output any
		err := d.Decode(&input)
		if err == nil && d.Decode(new(any)) != io.EOF {
			err = fmt.Errorf("ожидался один JSON документ")
		}
		if err == nil {
			output, err = run(input)
		}
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			output = map[string]string{"error": err.Error()}
		}
		json.NewEncoder(w).Encode(output)
	}
}

type query struct {
	topology.Graph
	Source string `json:"source"`
	Target string `json:"target"`
}

func routes(dir string) http.Handler {
	mux := http.NewServeMux()
	registerCluster(mux)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("POST /api/import", endpoint(func(docs []json.RawMessage) (any, error) { return topology.Import(docs) }))
	mux.HandleFunc("POST /api/preview", endpoint(func(g topology.Graph) (any, error) { return g.Preview() }))
	mux.HandleFunc("POST /api/analyze", endpoint(func(q query) (any, error) {
		if err := q.Validate(); err != nil {
			return nil, err
		}
		return map[string]any{"segments": q.Segments(), "path": q.Path(q.Source, q.Target)}, nil
	}))
	mux.Handle("GET /", http.FileServer(http.Dir(dir)))
	return mux
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8088", "listen address")
	dir := flag.String("web", "web/dist", "static UI directory")
	flag.Parse()
	s := &http.Server{Addr: *addr, Handler: routes(*dir), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second}
	log.Printf("KuSeg http://%s", *addr)
	log.Fatal(s.ListenAndServe())
}
