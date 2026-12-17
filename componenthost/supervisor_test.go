package componenthost

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/AviaryDevs/solovey-host/hostref"
)

type recordingLifecycle struct {
	id     string
	events *[]string
}

type retryStopLifecycle struct {
	recordingLifecycle
	failures int
}

func (l *retryStopLifecycle) Stop(ctx context.Context) error {
	if err := l.recordingLifecycle.Stop(ctx); err != nil {
		return err
	}
	if l.failures > 0 {
		l.failures--
		return errors.New("stop failed")
	}
	return nil
}

func (l recordingLifecycle) Start(context.Context, Ports) error {
	*l.events = append(*l.events, "start:"+l.id)
	return nil
}

func (l recordingLifecycle) Stop(context.Context) error {
	*l.events = append(*l.events, "stop:"+l.id)
	return nil
}

func TestSupervisorReconcileStartsAndStopsChangedComponents(t *testing.T) {
	var events []string
	components := []Entry{
		testComponent("alpha", &events),
		testComponent("beta", &events),
	}
	active := []Entry{components[0]}
	supervisor := newSupervisorFixture()
	load := func() ([]Entry, error) {
		return active, nil
	}

	if err := supervisor.Reconcile(t.Context(), load); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := supervisor.Reconcile(t.Context(), load); err != nil {
		t.Fatalf("idempotent start: %v", err)
	}
	active = []Entry{components[1]}
	if err := supervisor.Reconcile(t.Context(), load); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	want := []string{"start:alpha", "stop:alpha", "start:beta"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events = %#v, want %#v", events, want)
	}
}

func TestSupervisorStopStopsRunningComponentsInReverseOrder(t *testing.T) {
	var events []string
	components := []Entry{
		testComponent("alpha", &events),
		testComponent("beta", &events),
	}
	supervisor := newSupervisorFixture()
	load := func() ([]Entry, error) {
		return components, nil
	}

	if err := supervisor.Reconcile(t.Context(), load); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := supervisor.Stop(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}

	want := []string{"start:alpha", "start:beta", "stop:beta", "stop:alpha"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events = %#v, want %#v", events, want)
	}
}

func TestSupervisorStopRetainsFailedComponentsForRetry(t *testing.T) {
	var events []string
	lifecycleValue := &retryStopLifecycle{recordingLifecycle: recordingLifecycle{id: "retry", events: &events}, failures: 1}
	component := Entry{ID: "retry", Lifecycle: lifecycleValue, Ports: Ports{Host: hostref.Local()}}
	supervisor := newSupervisorFixture()
	if err := supervisor.Reconcile(t.Context(), func() ([]Entry, error) { return []Entry{component}, nil }); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.Stop(context.Background()); err == nil {
		t.Fatal("failed stop was reported as success")
	}
	if !supervisor.Retained("retry") {
		t.Fatal("failed component was forgotten instead of retained for retry")
	}
	if err := supervisor.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if supervisor.Retained("retry") {
		t.Fatal("successfully retried component remained running")
	}
}

func newSupervisorFixture() *Supervisor {
	store := new(LifecycleObservations)
	return NewSupervisor(store.NewPublisher(), nil)
}

func testComponent(id string, events *[]string) Entry {
	return Entry{ID: id, Lifecycle: recordingLifecycle{id: id, events: events}, Ports: Ports{Host: hostref.Local()}}
}
