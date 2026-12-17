package componenthost

import (
	"context"
	"testing"

	"github.com/AviaryDevs/solovey-host/hostref"
)

func TestRemovalRetainsFailedLifecycleAuthority(t *testing.T) {
	const id = "test-removal-authority"
	var events []string
	owner := &retryStopLifecycle{recordingLifecycle: recordingLifecycle{id: id, events: &events}, failures: 1}
	store := new(LifecycleObservations)
	s := NewSupervisor(store.NewPublisher(), nil)
	load := func() ([]Entry, error) {
		return []Entry{{ID: id, Lifecycle: owner, Ports: Ports{Host: hostref.Local()}}}, nil
	}
	if err := s.Reconcile(t.Context(), load); err != nil {
		t.Fatal(err)
	}
	committed := false
	commit := func() error { committed = true; return nil }
	if err := s.TryAdmitRemoval(t.Context(), id, commit); err == nil || committed {
		t.Fatal("running component admitted removal")
	}
	if err := s.Stop(t.Context()); err == nil {
		t.Fatal("expected failed Stop")
	}
	if err := s.TryAdmitRemoval(t.Context(), id, commit); err == nil || committed {
		t.Fatal("failed Stop discarded lifecycle authority")
	}
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.TryAdmitRemoval(t.Context(), id, commit); err != nil || !committed {
		t.Fatalf("released instance remained blocked: %v", err)
	}
}

func TestRemovalFencesStartAndUnknownIncarnation(t *testing.T) {
	const id = "test-removal-fence"
	store := new(LifecycleObservations)
	s := NewSupervisor(store.NewPublisher(), nil)
	called := false
	commit := func() error {
		called = true
		if s.mu.TryLock() {
			s.mu.Unlock()
			t.Error("Start was not excluded")
		}
		return nil
	}
	if err := s.TryAdmitRemoval(t.Context(), id, commit); err != nil || !called {
		t.Fatalf("clean current supervisor: %v", err)
	}
	called = false
	s.mu.Lock()
	err := s.TryAdmitRemoval(t.Context(), id, commit)
	s.mu.Unlock()
	if err == nil || called {
		t.Fatal("busy lifecycle admitted a commit")
	}
	s.observations.RecordStart(id, false)
	if err := s.TryAdmitRemoval(t.Context(), id, commit); err == nil || called {
		t.Fatal("unknown failed Start admitted a commit")
	}
	_ = store.NewPublisher()
	if err := s.TryAdmitRemoval(t.Context(), id, commit); err == nil || called {
		t.Fatal("old supervisor incarnation admitted a commit")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.TryAdmitRemoval(ctx, id, commit); err == nil || called {
		t.Fatal("canceled removal admitted a commit")
	}
}
