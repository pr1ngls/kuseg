package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"
)

func TestRoutes(t *testing.T) {
	h := routes(t.TempDir())
	call := func(path string, data []byte, code int) []byte {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("POST", "/api/"+path, bytes.NewReader(data)))
		if rr.Code != code {
			t.Fatalf("%s got %d: %s", path, rr.Code, rr.Body.String())
		}
		return rr.Body.Bytes()
	}
	g := call("import", []byte(`[{"kind":"Pod","metadata":{"name":"db","labels":{"app":"db"}},"spec":{"containers":[{}]}}]`), 200)
	call("analyze", g, 200)
	var policies []map[string]any
	if err := json.Unmarshal(call("preview", g, 200), &policies); err != nil || len(policies) != 1 {
		t.Fatal(err)
	}
	call("preview", []byte(`{}{}`), 400)
	call("import", []byte(`[]`), 400)
	call("apply", g, 405)
}

func TestClusterGuard(t *testing.T) {
	t.Setenv("KUBECONFIG", t.TempDir()+"/missing-kubeconfig")
	h := routes(t.TempDir())
	for _, tc := range []struct {
		host, origin, media, data string
		code                      int
	}{
		{"evil.test", "", "application/json", "{}", 403},
		{"localhost", "http://other.test", "application/json", "{}", 403},
		{"127.0.0.1:8088", "", "text/plain", "{}", 415},
		{"localhost", "", "application/json", `{"server":"https://other"}`, 400},
		{"localhost", "", "application/json", "{}", 400},
	} {
		r := httptest.NewRequest("POST", "/api/cluster/contexts", bytes.NewBufferString(tc.data))
		r.Host = tc.host
		r.Header.Set("Content-Type", tc.media)
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code || bytes.Contains(w.Body.Bytes(), []byte("missing-kubeconfig")) {
			t.Errorf("%+v %d %s", tc, w.Code, w.Body.String())
		}
	}
}

func TestWriteGuard(t *testing.T) {
	const token = "test-token-for-unit-tests-only-123456789"
	file := t.TempDir() + "/token"
	if err := os.WriteFile(file, []byte(token+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, key, origin string
		code              int
	}{
		{"", token, "", 403}, {file, "", "", 403}, {file, "bad", "", 403}, {file, token, "http://unsafe.test", 403}, {file, token, "", 400},
	} {
		t.Setenv("KUSEG_WRITE_TOKEN_FILE", tc.path)
		h := routes(t.TempDir())
		for _, route := range []string{"plan", "confirm", "rollback"} {
			r := httptest.NewRequest("POST", "/api/cluster/"+route, bytes.NewBufferString(`{"unexpected":"x"}`))
			r.Host = "localhost"
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+tc.key)
			r.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.code || bytes.Contains(w.Body.Bytes(), []byte(token)) {
				t.Errorf("%s %d", route, w.Code)
			}
		}
	}
}
