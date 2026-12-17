package domain

import "errors"

// Restore validates persisted progress against the immutable rule definition.
func (r Rule) Restore(last, streak uint64) (RuleEvaluation, error) {
	if r.required == 0 || streak > last || streak > r.required || (r.required == 1 && streak != 0) {
		return RuleEvaluation{}, errors.New("invalid stored rule progress")
	}
	return RuleEvaluation{rule: r, last: last, streak: streak}, nil
}
