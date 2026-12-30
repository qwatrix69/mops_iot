package config

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/pelletier/go-toml/v2"

	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/domain"
)

type Catalog struct {
	rules map[domain.DeviceID][]domain.Rule
}

func Read(src io.Reader) (*Catalog, error) {
	var cfg struct {
		Rules []struct {
			ID        string
			Device    string
			Field     string
			Threshold *float64
			Required  uint64
		}
	}
	if err := toml.NewDecoder(src).DisallowUnknownFields().Decode(&cfg); err != nil {
		return nil, err
	}
	if len(cfg.Rules) == 0 {
		return nil, errors.New("missing rules")
	}
	c := &Catalog{rules: make(map[domain.DeviceID][]domain.Rule)}
	seen := map[string]bool{}
	for _, v := range cfg.Rules {
		if seen[v.ID] || v.Threshold == nil {
			return nil, fmt.Errorf("duplicate ID or missing threshold for %q", v.ID)
		}
		r, err := domain.NewRule(domain.RuleID(v.ID), domain.DeviceID(v.Device), v.Field, *v.Threshold, v.Required)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", v.ID, err)
		}
		seen[v.ID] = true
		c.rules[r.Device()] = append(c.rules[r.Device()], r)
	}
	return c, nil
}

func (c *Catalog) ForDevice(ctx context.Context, id domain.DeviceID) ([]domain.Rule, error) {
	return slices.Clone(c.rules[id]), ctx.Err()
}

// All returns a copy for checking the persisted catalog before consumption.
func (c *Catalog) All() []domain.Rule {
	var out []domain.Rule
	for _, rules := range c.rules {
		out = append(out, rules...)
	}
	return out
}
