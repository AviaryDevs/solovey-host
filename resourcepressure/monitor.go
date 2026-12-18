package resourcepressure

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/AviaryDevs/solovey-host/scheduler"
)

type Collector interface {
	Collect(context.Context, time.Time) []Signal
}

// MonitorConfig binds an optional admission lease and durable observer. Persist
// runs under the lease before a changed snapshot becomes visible; it must not
// mutate or retain the supplied snapshots. A monitor does not require storage.
type MonitorConfig struct {
	Acquire      scheduler.OperationLease
	Persist      func(context.Context, Snapshot, Snapshot) error
	Now          func() time.Time
	PollInterval time.Duration
	PollTimeout  time.Duration
}

// Monitor serializes sample collection and evaluation. It runs synchronously
// on demand and only owns a polling loop while explicitly started.
type Monitor struct {
	mu        sync.RWMutex
	observeMu sync.Mutex
	evaluator *Evaluator
	collector Collector
	config    MonitorConfig
	current   Snapshot
	cancel    context.CancelFunc
	done      chan struct{}
}

func NewMonitor(evaluator *Evaluator, collector Collector, config MonitorConfig) *Monitor {
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.PollInterval <= 0 {
		config.PollInterval = SampleInterval
	}
	if config.PollTimeout <= 0 {
		config.PollTimeout = 5 * time.Second
	}
	return &Monitor{evaluator: evaluator, collector: collector, config: config,
		current: Snapshot{State: StateUnknown, ReasonCodes: []string{"pressure_not_observed"}}}
}

func (m *Monitor) Start(ctx context.Context) {
	if m == nil || m.evaluator == nil || m.collector == nil {
		return
	}
	m.mu.Lock()
	if m.done != nil {
		m.mu.Unlock()
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	m.cancel, m.done = cancel, done
	m.mu.Unlock()
	_ = m.Observe(runCtx)
	go func() {
		defer func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			cancel()
			m.cancel, m.done = nil, nil
			close(done)
		}()
		ticker := time.NewTicker(m.config.PollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				observeCtx, stopObserve := context.WithTimeout(runCtx, m.config.PollTimeout)
				_ = m.Observe(observeCtx)
				stopObserve()
			}
		}
	}()
}

func (m *Monitor) Stop(ctx context.Context) error {
	if m == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.RLock()
	cancel, done := m.cancel, m.done
	m.mu.RUnlock()
	if cancel == nil || done == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Monitor) Observe(ctx context.Context) error {
	if m == nil || m.evaluator == nil || m.collector == nil {
		return errors.New("resource pressure manager is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if m.config.Acquire != nil {
		leased, release, err := m.config.Acquire(ctx)
		if release != nil {
			defer release()
		}
		if err != nil {
			return err
		}
		if leased == nil || release == nil {
			return errors.New("resource pressure observation lease is unavailable")
		}
		ctx = leased
	}
	m.observeMu.Lock()
	defer m.observeMu.Unlock()
	now := m.config.Now()
	snapshot := m.evaluator.Evaluate(now, m.collector.Collect(ctx, now))
	m.mu.RLock()
	previous := m.current
	m.mu.RUnlock()
	if m.config.Persist != nil && (snapshot.State != previous.State || snapshot.Revision != previous.Revision) {
		if err := m.config.Persist(ctx, previous, snapshot); err != nil {
			return err
		}
	}
	m.mu.Lock()
	m.current = snapshot
	m.mu.Unlock()
	return nil
}

func (m *Monitor) Current() Snapshot {
	if m == nil || m.config.Now == nil {
		return Snapshot{State: StateUnknown, ReasonCodes: []string{"pressure_manager_unavailable"}}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	copySnapshot := m.current
	copySnapshot.Signals = append([]Signal(nil), m.current.Signals...)
	copySnapshot.ReasonCodes = append([]string(nil), m.current.ReasonCodes...)
	if copySnapshot.ObservedAt > 0 && m.config.Now().After(time.Unix(copySnapshot.ObservedAt, 0).Add(DefaultFreshness)) {
		copySnapshot.PreviousState, copySnapshot.State = copySnapshot.State, StateUnknown
		copySnapshot.ReasonCodes = []string{"pressure_snapshot_stale"}
	}
	return copySnapshot
}
