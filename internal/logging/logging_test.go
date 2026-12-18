package logging

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJSON(t *testing.T) {
	var buf bytes.Buffer
	logger("simulator", &buf).Warn("test\nline", "packetId", "p1", "sequence", 2, "error", errors.New("dial amqp://mops:secret@broker:5672"))
	var row map[string]any
	if err := json.Unmarshal(buf.Bytes(), &row); err != nil {
		t.Fatal(err)
	}
	if strings.Count(buf.String(), "\n") != 1 || strings.Contains(buf.String(), "secret") || row["service"] != "simulator" || row["level"] != "WARN" || row["@timestamp"] == nil || row["sequence"] != float64(2) || row["message"] != "test\nline" {
		t.Fatal(buf.String())
	}
}

func TestRotateAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "service.json")
	w := &rollingFile{path: path, limit: 4}
	defer w.close()
	for _, s := range []string{"1\n", "2\n", "3\n", "4\n", "5\n"} {
		if _, err := w.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
		w.close()
	}
	for file, want := range map[string]string{path: "5\n", path + ".1": "3\n4\n"} {
		data, err := os.ReadFile(file)
		if err != nil || string(data) != want {
			t.Fatal(file, err, string(data))
		}
	}
}
