package health

import (
	"context"
	"time"
)

// Require always executes the existing registry check. Cached evidence is not
// implicitly reused. Legacy checks without evidence remain usable through Check
// but cannot satisfy a revision/freshness-sensitive requirement.
func (r *Registry) Require(ctx context.Context, resourceID string, requirement Requirement) Result {
	result := r.Check(ctx, resourceID)
	if result.Evidence != nil && digest(requirement.DesiredRevision) {
		copy := *result.Evidence
		copy.DesiredRevision = requirement.DesiredRevision
		result.Evidence = &copy
	}
	if !result.Satisfies(requirement, time.Now()) && result.Status == StatusOK {
		result.Status, result.FactCode = StatusDegraded, "health_evidence_unsatisfied"
	}
	return result
}

func Require(ctx context.Context, resourceID string, requirement Requirement) Result {
	return Default.Require(ctx, resourceID, requirement)
}
