// Package domain evaluates a single rule for a single device.
package domain

import (
	"errors"
	"math"
	"strings"
)

var ErrGap = errors.New("missing previous packet")

type RuleID string
type DeviceID string

type Rule struct {
	id        RuleID
	device    DeviceID
	field     string
	threshold float64
	required  uint64 // 1 = instant, 2 or more = consecutive matches
}

func NewRule(id RuleID, device DeviceID, field string, threshold float64, required uint64) (Rule, error) {
	if strings.TrimSpace(string(id)) == "" || strings.TrimSpace(string(device)) == "" ||
		strings.TrimSpace(field) == "" || math.IsNaN(threshold) || math.IsInf(threshold, 0) || required == 0 {
		return Rule{}, errors.New("invalid rule")
	}
	return Rule{id, device, field, threshold, required}, nil
}

type Reading struct {
	Device       DeviceID
	PacketID     string
	Sequence     uint64
	Measurements map[string]float64
}

type RuleTriggered struct {
	RuleID   RuleID
	Device   DeviceID
	PacketID string
	Sequence uint64
	Field    string
	Value    float64
}

type RuleEvaluation struct {
	rule         Rule
	last, streak uint64
}

func (r Rule) Field() string        { return r.field }
func (r Rule) Threshold() float64   { return r.threshold }
func (r Rule) Required() uint64     { return r.required }
func (r Rule) ID() RuleID           { return r.id }
func (r Rule) IsInstant() bool      { return r.required == 1 }
func (r Rule) Device() DeviceID     { return r.device }
func (e RuleEvaluation) Rule() Rule { return e.rule }

func (r Rule) Start() RuleEvaluation          { return RuleEvaluation{rule: r} }
func (e RuleEvaluation) LastSequence() uint64 { return e.last }
func (e RuleEvaluation) Streak() uint64       { return e.streak }

// Apply returns a new state. The caller commits it together with any event.
func (e RuleEvaluation) Apply(p Reading) (RuleEvaluation, *RuleTriggered, error) {
	r := e.rule
	if r.required == 0 || p.Sequence == 0 || strings.TrimSpace(p.PacketID) == "" {
		return e, nil, errors.New("invalid rule or reading")
	}
	if p.Device != r.device || p.Sequence <= e.last {
		return e, nil, nil
	}
	if p.Sequence != e.last+1 {
		return e, nil, ErrGap
	}
	v, ok := p.Measurements[r.field]
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return e, nil, errors.New("invalid measurement")
	}
	e.last = p.Sequence
	if !ok || v <= r.threshold {
		e.streak = 0
		return e, nil, nil
	}
	if r.required > 1 {
		if e.streak == r.required {
			return e, nil, nil
		}
		e.streak++
		if e.streak < r.required {
			return e, nil, nil
		}
	}
	return e, &RuleTriggered{r.id, r.device, p.PacketID, p.Sequence, r.field, v}, nil
}
