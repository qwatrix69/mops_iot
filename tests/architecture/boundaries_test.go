// Package architecture verifies the production import graph of the three services.
package architecture

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

func TestServiceBoundaries(t *testing.T) {
	const root = "github.com/qwatrix69/mops_iot/services/"
	cmd := exec.Command("go", "list", "-deps", "-json=ImportPath,Imports,Standard", "./services/...")
	cmd.Dir = "../.."
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v: %s", err, stderr.String())
	}
	type pkg struct {
		ImportPath string
		Imports    []string
		Standard   bool
	}
	graph := map[string]pkg{}
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var p pkg
		if err := dec.Decode(&p); err != nil {
			t.Fatal(err)
		}
		graph[p.ImportPath] = p
	}
	for _, service := range []string{"iot-controller", "data-simulator", "rule-engine"} {
		for _, layer := range []string{"domain", "application"} {
			path := root + service + "/internal/" + layer
			if _, ok := graph[path]; !ok {
				t.Errorf("missing package %s", path)
			}
		}
	}
	for path, p := range graph {
		if !strings.HasPrefix(path, root) {
			continue
		}
		service, local, _ := strings.Cut(strings.TrimPrefix(path, root), "/")
		base := root + service + "/"
		for _, dep := range p.Imports {
			if strings.HasPrefix(dep, root) && !strings.HasPrefix(dep, base) {
				t.Errorf("cross-service dependency: %s -> %s", path, dep)
				continue
			}
			inner := strings.TrimPrefix(dep, base)
			switch {
			case under(local, "internal/domain"), under(local, "internal/application"):
				if under(inner, "internal/domain") || (under(local, "internal/application") && under(inner, "internal/application")) {
					continue
				}
				if graph[dep].Standard && !under(dep, "net") && !under(dep, "database") && dep != "os" && dep != "encoding/json" {
					continue
				}
				t.Errorf("outer dependency in core: %s -> %s", path, dep)
			case under(local, "internal/adapters"):
				if under(inner, "cmd") || (under(inner, "internal/adapters") && !under(inner, local)) {
					t.Errorf("adapter depends on wiring or another adapter: %s -> %s", path, dep)
				}
			}
		}
	}
}

func under(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}
