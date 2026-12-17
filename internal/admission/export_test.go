package admission

import (
	"time"

	"autoresearcher/internal/novelty"
)

// EvaluateAt deliberately exists only in the test binary.
func EvaluateAt(runDir, policyPath string, now time.Time) (Scorecard, error) {
	return evaluateDir(runDir, policyPath, func(b novelty.ClearanceBundle, p novelty.Policy, family string) error {
		return novelty.VerifyClearance(b, p, family, now)
	})
}
