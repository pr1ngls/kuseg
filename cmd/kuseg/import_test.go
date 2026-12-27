//go:build integration

package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os/exec"
	"testing"
)

// TestFileImport exercises the actual browser codecs and HTTP handlers without
// opening a socket. Requires Node 22.18+ and npm install in web/.
func TestFileImport(t *testing.T) {
	js := func(script string, input []byte) []byte {
		cmd := exec.Command("node", "--experimental-strip-types", "--input-type=module", "-e",
			`import {readFileSync} from "node:fs"; import {parseInput,serialize} from "./src/yaml.ts";`+script)
		cmd.Dir = "../../web"
		cmd.Stdin = bytes.NewReader(input)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("node: %v %s", err, stderr.Bytes())
		}
		return out
	}
	h := routes(t.TempDir())
	post := func(path string, data []byte) []byte {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("POST", "/api/"+path, bytes.NewReader(data)))
		if rr.Code != 200 {
			t.Fatal(rr.Body.String())
		}
		return rr.Body.Bytes()
	}
	docs := js(`console.log(JSON.stringify(parseInput(readFileSync("../lab/workloads.yaml","utf8"))))`, nil)
	graph := post("import", docs)
	var q query
	if err := json.Unmarshal(graph, &q); err != nil || len(q.Nodes) != 3 || len(q.Edges) != 1 {
		t.Fatalf("import: %v %s", err, graph)
	}
	q.Source = "kuseg-test/Deployment/web"
	q.Target = "kuseg-test/Deployment/api"
	queryJSON, _ := json.Marshal(q)
	var a struct {
		Path     []string
		Segments map[string]int
	}
	if err := json.Unmarshal(post("analyze", queryJSON), &a); err != nil || len(a.Path) != 2 || len(a.Segments) != 3 {
		t.Fatalf("analysis: %v %+v", err, a)
	}
	t.Log(a)
	policies := post("preview", graph)
	output := js(`import {parseAllDocuments} from "yaml";
 const values=JSON.parse(readFileSync(0,"utf8"))
 const yaml=serialize(values)
 console.log(JSON.stringify(parseAllDocuments(yaml).map(d=>d.toJS())))`, policies)
	var decoded []map[string]any
	if err := json.Unmarshal(output, &decoded); err != nil || len(decoded) != 3 {
		t.Fatal(err)
	}
	roundtrip, _ := json.Marshal(decoded)
	if !bytes.Equal(bytes.TrimSpace(policies), roundtrip) {
		t.Fatal("policy changed during YAML round-trip")
	}
}
