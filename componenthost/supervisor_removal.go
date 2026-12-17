package componenthost

import (
	"context"
	"errors"
	"github.com/AviaryDevs/solovey-host/componenthost/manifest"
)

// TryAdmitRemoval excludes Start and Stop while the installed-state owner
// performs its final trusted read/metadata commit. Resource/feature inspectors
// must run before this fence; it is not a generic cleanup callback.
func (s *Supervisor) TryAdmitRemoval(ctx context.Context, id string, commit func() error) error {
	if s == nil || ctx == nil || commit == nil {
		return errors.New("component removal lifecycle boundary is unavailable")
	}
	if err := manifest.ValidateID(id); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.mu.TryLock() {
		return errors.New("component lifecycle is busy")
	}
	defer s.mu.Unlock()
	if s.retains(id) {
		return errors.New("component runtime instance is retained")
	}
	observation, current := s.observations.Snapshot(id)
	if !current || observation.InstanceRetention == InstanceRetained || observation.Phase == LifecycleStartFailed {
		return errors.New("component runtime instance state is unresolved")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return commit()
}
