package componenthost

import (
	"fmt"
	"testing"
	"time"
)

func TestLifecycleWithoutResultsNeverClaimsReadinessOrRelease(t *testing.T) {
	var lifecycleResults LifecycleObservations
	lifecycleResults.NewPublisher()
	for _, fixture := range []struct {
		name      string
		installed bool
		available bool
		phase     string
	}{
		{"installed", true, true, LifecycleNotObserved},
		{"binary absent", true, false, LifecycleBinaryAbsent},
		{"not installed", false, true, LifecycleNotInstalled},
		{"removed and absent", false, false, LifecycleNotInstalled},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			result := lifecycleResults.Describe("fixture", fixture.installed, fixture.available)
			if result.Phase != fixture.phase || result.InstanceRetention != InstanceUnknown || result.ObservedAt != nil || result.Source == "" || result.ReasonCode == "" {
				t.Fatalf("unsupported lifecycle authority: %+v", result)
			}
		})
	}
}

func TestLifecycleEpochRejectsLateResultsAndClonesTime(t *testing.T) {
	var lifecycleResults LifecycleObservations
	old := lifecycleResults.NewPublisher()
	old.RecordStart("fixture", true)
	current := lifecycleResults.NewPublisher()
	old.RecordStop("fixture", true)
	if got := lifecycleResults.Describe("fixture", true, true); got.Phase != LifecycleNotObserved {
		t.Fatalf("old incarnation published into new one: %+v", got)
	}
	current.RecordStop("fixture", false)
	result := lifecycleResults.Describe("fixture", false, false)
	if result.Phase != LifecycleStopFailed || result.InstanceRetention != InstanceRetained || result.ObservedAt == nil || result.Source != "componenthost.supervisor" {
		t.Fatalf("metadata hid retained failed Stop: %+v", result)
	}
	observedAt := *result.ObservedAt
	*result.ObservedAt = time.Time{}
	if got := lifecycleResults.Describe("fixture", true, true); !got.ObservedAt.Equal(observedAt) {
		t.Fatal("reader modified the retained observation")
	}
}

func TestLifecycleObservationStorageIsBounded(t *testing.T) {
	var lifecycleResults LifecycleObservations
	publisher := lifecycleResults.NewPublisher()
	for i := 0; i < MaxLifecycleObservations+10; i++ {
		publisher.RecordStart(fmt.Sprintf("fixture-%03d", i), true)
	}
	publisher.RecordStart("invalid/id", true)
	lifecycleResults.mu.RLock()
	count := len(lifecycleResults.results)
	lifecycleResults.mu.RUnlock()
	if count != MaxLifecycleObservations {
		t.Fatalf("unexpected observation count: %d", count)
	}
	if got := lifecycleResults.Describe("fixture-256", true, true); got.Phase != LifecycleNotObserved || got.InstanceRetention != InstanceUnknown {
		t.Fatalf("unrecorded owner became known: %+v", got)
	}
	publisher.RecordStop("fixture-000", true)
	if got := lifecycleResults.Describe("fixture-000", true, true); got.Phase != LifecycleStopped {
		t.Fatalf("capacity prevented updating an existing owner: %+v", got)
	}
}
