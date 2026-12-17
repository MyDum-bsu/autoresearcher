package admission

import (
	"context"
	"time"

	"autoresearcher/internal/novelty"
)

// WithTestControls is only compiled for admission's external tests. Keep the
// replacement local to one run so parallel tests cannot affect each other.
func (o FalsifyOptions) WithTestControls(run func(context.Context, string) error) FalsifyOptions {
	o.runControls = run
	return o
}

// EvaluateAt deliberately exists only in the test binary.
func EvaluateAt(runDir, policyPath string, now time.Time) (Scorecard, error) {
	return evaluateDir(runDir, policyPath, func(b novelty.ClearanceBundle, p novelty.Policy, family string) error {
		return novelty.VerifyClearance(b, p, family, now)
	})
}
