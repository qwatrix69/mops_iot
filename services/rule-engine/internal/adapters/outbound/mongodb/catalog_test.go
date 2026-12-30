package mongodb

import (
	"slices"
	"testing"

	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/domain"
)

func TestDefinitions(t *testing.T) {
	rule := func(id domain.RuleID, device domain.DeviceID, field string, threshold float64, required uint64) domain.Rule {
		r, err := domain.NewRule(id, device, field, threshold, required)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	a, b := rule("a", "42", "A", 5, 1), rule("b", "42", "A", 5, 10)
	want := definitions([]domain.Rule{a, b})
	if !slices.Equal(want, definitions([]domain.Rule{b, a})) {
		t.Fatal("order affected rules")
	}
	for _, other := range []domain.Rule{rule("c", "42", "A", 5, 10), rule("b", "7", "A", 5, 10), rule("b", "42", "B", 5, 10), rule("b", "42", "A", 6, 10), rule("b", "42", "A", 5, 11)} {
		if slices.Equal(want, definitions([]domain.Rule{a, other})) {
			t.Fatalf("missed change %v", other)
		}
	}
}
