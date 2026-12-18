package resourcepressure

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type collectorFunc func(context.Context, time.Time) []Signal

func (f collectorFunc) Collect(ctx context.Context, now time.Time) []Signal { return f(ctx, now) }

func sampleCollector(_ context.Context, now time.Time) []Signal {
	return []Signal{{ID: "fixture.used_ratio", Status: ProviderSupported, Value: .2, Unit: "ratio",
		ObservedAt: now.Unix(), ExpiresAt: now.Add(time.Minute).Unix()}}
}

func fixtureEvaluator(t *testing.T) *Evaluator {
	t.Helper()
	evaluator, err := NewEvaluator([]Threshold{{ID: "fixture.used_ratio", Direction: HigherIsWorse,
		Warning: .8, Constrained: .9, Critical: .96, Required: true}})
	if err != nil {
		t.Fatal(err)
	}
	return evaluator
}

func TestMonitorSerializesObservationCycles(t *testing.T) {
	var active, maxActive atomic.Int32
	collector := collectorFunc(func(ctx context.Context, now time.Time) []Signal {
		count := active.Add(1)
		for maximum := maxActive.Load(); count > maximum && !maxActive.CompareAndSwap(maximum, count); maximum = maxActive.Load() {
		}
		time.Sleep(20 * time.Millisecond)
		active.Add(-1)
		return sampleCollector(ctx, now)
	})
	monitor := NewMonitor(fixtureEvaluator(t), collector, MonitorConfig{})
	var workers sync.WaitGroup
	workers.Add(2)
	for range 2 {
		go func() {
			defer workers.Done()
			if err := monitor.Observe(t.Context()); err != nil {
				t.Errorf("Observe() error = %v", err)
			}
		}()
	}
	workers.Wait()
	if maximum := maxActive.Load(); maximum != 1 {
		t.Fatalf("observation cycles overlapped: max active = %d", maximum)
	}
}

func TestMonitorCanRestartAfterStop(t *testing.T) {
	monitor := NewMonitor(fixtureEvaluator(t), collectorFunc(sampleCollector), MonitorConfig{PollInterval: time.Hour})
	monitor.Start(t.Context())
	monitor.mu.RLock()
	firstDone := monitor.done
	monitor.mu.RUnlock()
	if err := monitor.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	monitor.Start(t.Context())
	monitor.mu.RLock()
	secondDone := monitor.done
	monitor.mu.RUnlock()
	if secondDone == nil || secondDone == firstDone {
		t.Fatal("Start after Stop did not create a new lifecycle generation")
	}
	if err := monitor.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestMonitorPublishesOnlyUnderLeaseAfterPersistence(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	refused := errors.New("lease unavailable")
	failed := errors.New("persistence failed")
	type leaseKey struct{}
	var monitor *Monitor
	var leased, acquired bool
	var persisted int
	monitor = NewMonitor(fixtureEvaluator(t), collectorFunc(func(ctx context.Context, now time.Time) []Signal {
		if !leased || ctx.Value(leaseKey{}) != true {
			t.Fatal("collection did not hold the supplied lease")
		}
		return sampleCollector(ctx, now)
	}), MonitorConfig{
		Now: func() time.Time { return now },
		Acquire: func(ctx context.Context) (context.Context, func(), error) {
			if !acquired {
				return nil, nil, refused
			}
			leased = true
			return context.WithValue(ctx, leaseKey{}, true), func() { leased = false }, nil
		},
		Persist: func(ctx context.Context, previous, next Snapshot) error {
			if !leased || ctx.Value(leaseKey{}) != true || monitor.Current().Revision != previous.Revision || next.Revision == 0 {
				t.Fatal("persistence did not see the prior published snapshot under the lease")
			}
			persisted++
			if persisted == 1 {
				return failed
			}
			return nil
		},
	})
	if err := monitor.Observe(t.Context()); !errors.Is(err, refused) || persisted != 0 {
		t.Fatalf("refused lease was not enforced: %v", err)
	}
	acquired = true
	if err := monitor.Observe(t.Context()); !errors.Is(err, failed) || leased || monitor.Current().Revision != 0 {
		t.Fatalf("failed persistence published or leaked its lease: %v", err)
	}
	now = now.Add(SampleInterval)
	if err := monitor.Observe(t.Context()); err != nil || leased || persisted != 2 || monitor.Current().Revision == 0 {
		t.Fatalf("retry did not publish: %v", err)
	}
	current := monitor.Current()
	current.Signals[0].ID = "mutated"
	if monitor.Current().Signals[0].ID == "mutated" {
		t.Fatal("callers can mutate the published pressure state")
	}
	now = now.Add(DefaultFreshness + time.Second)
	if got := monitor.Current(); got.State != StateUnknown || got.ReasonCodes[0] != "pressure_snapshot_stale" {
		t.Fatalf("expired observation was trusted: %#v", got)
	}
}
