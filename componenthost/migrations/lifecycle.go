// Package migrations owns stable component migration identities and neutral
// journal transitions. Consumers provide storage and migration ordering.
package migrations

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/AviaryDevs/solovey-host/componenthost/manifest"
)

type Step struct {
	OwnerID  string
	StepID   string
	Checksum string
	Version  string
}

func StepFor(item manifest.Manifest) (Step, error) {
	item = item.Normalized()
	if err := item.Validate(); err != nil {
		return Step{}, err
	}
	checksum := item.Database.MigrationChecksum
	version := item.Database.MigrationVersion
	if checksum == "" {
		data, _ := json.Marshal(struct{ ID, Version, Delivery string }{item.ID, item.Version, string(item.Delivery)})
		sum := sha256.Sum256(data)
		checksum, version = hex.EncodeToString(sum[:]), item.Version
	}
	return Step{OwnerID: item.ID, StepID: "component-schema:" + version,
		Checksum: checksum, Version: version}, nil
}

var (
	ErrInvalidStep     = errors.New("component migration step is invalid")
	ErrChecksumChanged = errors.New("component migration checksum changed")
	ErrInvalidState    = errors.New("component migration journal state is invalid")
	errMissingJournal  = errors.New("component migration journal callbacks are required")
)

func (s Step) Valid() bool { return s.OwnerID != "" && s.StepID != "" && len(s.Checksum) == 64 }

const (
	Pending          = "PENDING"
	Running          = "RUNNING"
	Applied          = "APPLIED"
	Failed           = "FAILED"
	RecoveryRequired = "RECOVERY_REQUIRED"
	Compatible       = "COMPATIBLE"
)

type Disposition uint8

const (
	Skip Disposition = iota
	Start
	Retry
	Refuse
)

type Status struct{ State, Compatibility, ErrorCode string }

type JournalEntry struct{ Checksum, State string }

// Decide compares the requested immutable step with the recorded entry. The
// storage owner persists the returned status before reporting an error.
func Decide(step Step, prior *JournalEntry) (Disposition, Status, error) {
	if !step.Valid() {
		return Refuse, Status{}, ErrInvalidStep
	}
	next := Status{State: Running, Compatibility: Compatible}
	if prior == nil {
		return Start, next, nil
	}
	if prior.Checksum != step.Checksum {
		return Refuse, Status{RecoveryRequired, "CHECKSUM_MISMATCH", "migration_checksum_mismatch"}, ErrChecksumChanged
	}
	switch prior.State {
	case Applied:
		return Skip, Status{}, nil
	case Pending, Running, Failed, RecoveryRequired:
		return Retry, next, nil
	default:
		return Refuse, Status{RecoveryRequired, "STATE_INVALID", "migration_state_invalid"}, ErrInvalidState
	}
}

func Finished(migrationErr error) Status {
	if migrationErr != nil {
		return Status{State: Failed, ErrorCode: "component_migration_failed"}
	}
	return Status{State: Applied}
}

func FailedPostcondition() Status {
	return Status{RecoveryRequired, "POSTCONDITION_FAILED", "component_schema_validation_failed"}
}

// Execute runs one step after admission. Both admission and finalization
// must be bound before it can run; a postcondition check also needs its
// failure recorder. It distinguishes admission from execution failures.
func Execute(step Step, begin func(Step) (bool, error), finish func(Step, error) error,
	migrate, validate func() error, validationFailed func(Step) error,
) (applied bool, runErr, admissionErr error) {
	if begin == nil || finish == nil || (validate != nil && validationFailed == nil) {
		return false, nil, errMissingJournal
	}
	run, err := begin(step)
	if err != nil {
		return false, nil, err
	}
	if !run {
		if validate != nil {
			if err := validate(); err != nil {
				return false, errors.Join(err, validationFailed(step)), nil
			}
		}
		return false, nil, nil
	}
	if migrate != nil {
		runErr = migrate()
	}
	finishErr := finish(step, runErr)
	return runErr == nil && finishErr == nil, errors.Join(finishErr, runErr), nil
}
