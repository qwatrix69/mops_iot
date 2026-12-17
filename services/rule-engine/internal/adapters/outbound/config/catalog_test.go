package config

import (
	"strings"
	"testing"
)

func TestRules(t *testing.T) {
	const good = `[[rules]]
id="a"
device="42"
field="A"
threshold=0.0
required=1
`
	for _, bad := range []string{"", good + good, good + "extra=true", strings.Replace(good, "threshold=0.0", "", 1), strings.Replace(good, "required=1", "required=0", 1)} {
		if _, err := Read(strings.NewReader(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	c, err := Read(strings.NewReader(good))
	if err != nil {
		t.Fatal(err)
	}
	rules, err := c.ForDevice(t.Context(), "42")
	if err != nil || len(rules) != 1 || rules[0].ID() != "a" {
		t.Fatal("wrong catalog")
	}
}
