package componenthost

import (
	"context"
	"errors"
	"sync"
)

// Supervisor retains the actual lifecycle instances and serializes admission,
// reconcile, drain and removal. Construction starts no component or worker.
// Products still own the selection of installed/enabled entries and the ports
// admitted for those entries.
type Supervisor struct {
	mu           sync.Mutex
	running      []Entry
	observations LifecyclePublisher
	onReconciled func()
}

// NewSupervisor binds observations for this incarnation. onReconciled is an
// optional cache invalidation callback; it must not reenter the supervisor.
func NewSupervisor(observations LifecyclePublisher, onReconciled func()) *Supervisor {
	return &Supervisor{observations: observations, onReconciled: onReconciled}
}

// Reconcile loads admitted entries while holding the same serialization as
// their Start/Stop calls, so removal cannot overtake stale admission.
func (s *Supervisor) Reconcile(ctx context.Context, load func() ([]Entry, error)) error {
	if s == nil || load == nil {
		return errors.New("component lifecycle admission is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	active, err := load()
	if err != nil {
		return err
	}
	s.running, err = Reconcile(ctx, s.running, active, s.observations)
	if s.onReconciled != nil {
		s.onReconciled()
	}
	return err
}

// Stop drains retained instances. A failed Stop remains retained for retry.
func (s *Supervisor) Stop(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	s.running, err = Stop(ctx, s.running, s.observations)
	return err
}

func (s *Supervisor) ComponentStarted(id string) bool {
	if s == nil {
		return false
	}
	observation, current := s.observations.Snapshot(id)
	return current && observation.Phase == LifecycleStarted
}

// Retained reports only whether the local instance is still tracked. Absence
// does not prove that durable or privileged component resources are safe.
func (s *Supervisor) Retained(id string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.retains(id)
}

func (s *Supervisor) retains(id string) bool {
	for _, entry := range s.running {
		if entry.ID == id {
			return true
		}
	}
	return false
}
