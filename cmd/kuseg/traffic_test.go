package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kuseg/internal/cluster"
)

func TestInitialTraffic(t *testing.T) {
	s := trafficService{directory: t.TempDir(), stats: true}
	selection := cluster.Selection{Context: "lab", Namespace: "test"}
	if s.initial(selection, nil) != nil {
		t.Fatal("missing file")
	}
	for _, test := range []struct {
		context string
		age     time.Duration
		valid   bool
	}{
		{"lab", 5 * time.Second, true},
		{"lab", 2 * time.Minute, false},
		{"lab", -2 * time.Minute, false},
		{"other", time.Second, false},
	} {
		data := fmt.Sprintf(`{"kind":"KuSegConntrack","context":%q,"namespace":"test","time":%q,"connections":[]}`, test.context, time.Now().Add(-test.age).Format(time.RFC3339))
		if err := os.WriteFile(filepath.Join(s.directory, "test.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if (s.initial(selection, nil) != nil) != test.valid {
			t.Fatal(test)
		}
	}
}
