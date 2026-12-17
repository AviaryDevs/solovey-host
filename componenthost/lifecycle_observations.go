package componenthost

import (
	"sync"
	"time"

	"github.com/AviaryDevs/solovey-host/componenthost/manifest"
)

const (
	MaxLifecycleObservations = 256
	LifecycleStarted         = "STARTED"
	LifecycleStartFailed     = "START_FAILED"
	LifecycleStopped         = "STOPPED"
	LifecycleStopFailed      = "STOP_FAILED"
	LifecycleNotObserved     = "NOT_OBSERVED"
	LifecycleBinaryAbsent    = "BINARY_ABSENT"
	LifecycleNotInstalled    = "NOT_INSTALLED"
	InstanceRetained         = "RETAINED"
	InstanceReleased         = "RELEASED"
	InstanceUnknown          = "UNKNOWN"
)

// LifecycleObservations contains one product's bounded process-local results.
// It has no process-global instance and never owns a worker or a resource.
type LifecycleObservations struct {
	mu      sync.RWMutex
	epoch   uint64
	results map[string]LifecycleObservation
}

// LifecyclePublisher belongs to one supervisor incarnation. New construction
// starts a new process-local observation epoch; older publishers cannot replace
// its results after a late lifecycle call completes.
type LifecyclePublisher struct {
	store *LifecycleObservations
	epoch uint64
}

func (lifecycleResults *LifecycleObservations) NewPublisher() LifecyclePublisher {
	lifecycleResults.mu.Lock()
	defer lifecycleResults.mu.Unlock()
	lifecycleResults.epoch++
	lifecycleResults.results = make(map[string]LifecycleObservation)
	return LifecyclePublisher{store: lifecycleResults, epoch: lifecycleResults.epoch}
}

func (p LifecyclePublisher) RecordStart(id string, succeeded bool) {
	phase, retention, reason := LifecycleStartFailed, InstanceUnknown, "START_FAILED"
	if succeeded {
		phase, retention, reason = LifecycleStarted, InstanceRetained, "START_RETURNED"
	}
	p.record(id, phase, retention, reason)
}

func (p LifecyclePublisher) RecordStop(id string, succeeded bool) {
	phase, retention, reason := LifecycleStopFailed, InstanceRetained, "STOP_FAILED"
	if succeeded {
		phase, retention, reason = LifecycleStopped, InstanceReleased, "STOP_RETURNED"
	}
	p.record(id, phase, retention, reason)
}

// Snapshot reports this supervisor incarnation's last result. Current is false
// for a replaced publisher; no result in a current incarnation stays unknown.
func (p LifecyclePublisher) Snapshot(id string) (result LifecycleObservation, current bool) {
	lifecycleResults := p.store
	if lifecycleResults == nil {
		return LifecycleObservation{}, false
	}
	lifecycleResults.mu.RLock()
	defer lifecycleResults.mu.RUnlock()
	if p.epoch == 0 || p.epoch != lifecycleResults.epoch {
		return LifecycleObservation{}, false
	}
	result, exists := lifecycleResults.results[id]
	if !exists {
		return LifecycleObservation{Phase: LifecycleNotObserved, InstanceRetention: InstanceUnknown,
			Source: "componenthost.supervisor", ReasonCode: "NO_LIFECYCLE_RESULT"}, true
	}
	return cloneLifecycleObservation(result), true
}

func (p LifecyclePublisher) record(id, phase, retention, reason string) {
	lifecycleResults := p.store
	if lifecycleResults == nil || manifest.ValidateID(id) != nil {
		return
	}
	lifecycleResults.mu.Lock()
	defer lifecycleResults.mu.Unlock()
	if p.epoch == 0 || p.epoch != lifecycleResults.epoch {
		return
	}
	if _, exists := lifecycleResults.results[id]; !exists && len(lifecycleResults.results) >= MaxLifecycleObservations {
		return
	}
	now := time.Now().UTC()
	lifecycleResults.results[id] = LifecycleObservation{
		Phase: phase, InstanceRetention: retention, Source: "componenthost.supervisor", ObservedAt: &now, ReasonCode: reason,
	}
}

func (lifecycleResults *LifecycleObservations) Describe(id string, installed, availableInBinary bool) LifecycleObservation {
	lifecycleResults.mu.RLock()
	result, exists := lifecycleResults.results[id]
	lifecycleResults.mu.RUnlock()
	if exists {
		// Eligibility changes must not hide a failed Stop or any other actual
		// lifecycle result. Copy the timestamp so callers cannot rewrite it.
		return cloneLifecycleObservation(result)
	}
	result = LifecycleObservation{Phase: LifecycleNotObserved, InstanceRetention: InstanceUnknown,
		Source: "componenthost.supervisor", ReasonCode: "NO_LIFECYCLE_RESULT"}
	if !installed {
		result.Phase, result.Source, result.ReasonCode = LifecycleNotInstalled, "componenthost.installstate", "OWNER_NOT_INSTALLED"
	} else if !availableInBinary {
		result.Phase, result.Source, result.ReasonCode = LifecycleBinaryAbsent, "componenthost.registry", "OWNER_BINARY_ABSENT"
	}
	return result
}

func cloneLifecycleObservation(result LifecycleObservation) LifecycleObservation {
	if result.ObservedAt != nil {
		observedAt := *result.ObservedAt
		result.ObservedAt = &observedAt
	}
	return result
}
