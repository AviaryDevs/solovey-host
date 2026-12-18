package migrations

import (
	"errors"
	"strings"
	"testing"

	"github.com/AviaryDevs/solovey-host/componenthost/manifest"
)

func TestStepForPreservesLegacyAndDurableIdentities(t *testing.T) {
	item := manifest.Manifest{ID: "fixture-beta", Name: "Fixture Beta", Version: "1", Delivery: manifest.DeliveryInProcess}
	legacy, err := StepFor(item)
	if err != nil || legacy != (Step{OwnerID: item.ID, StepID: "component-schema:1", Checksum: "e6131745f22940e5c7adb95d7097a2920bcbcc6c3db598cd4814e1ecd7c3f508", Version: "1"}) {
		t.Fatalf("legacy migration identity changed: %+v, %v", legacy, err)
	}
	item.Name = "Renamed"
	if renamed, err := StepFor(item); err != nil || renamed != legacy {
		t.Fatalf("display name changed migration identity: %+v, %v", renamed, err)
	}
	item.Database = manifest.Database{MigrationVersion: "2", Tables: []string{"fixture_table"}}
	current, err := StepFor(item)
	declared := item.Normalized().Database
	if err != nil || current.StepID != "component-schema:2" || current.Version != "2" || current.Checksum != declared.MigrationChecksum || current.Checksum == legacy.Checksum {
		t.Fatalf("durable migration did not use the declaration: %+v, %v", current, err)
	}
}

func TestDecideKeepsAcceptedChecksumAndRetrySemantics(t *testing.T) {
	step := Step{OwnerID: "fixture", StepID: "component-schema:1", Checksum: strings.Repeat("a", 64)}
	if mode, status, err := Decide(step, nil); mode != Start || status != (Status{State: Running, Compatibility: Compatible}) || err != nil {
		t.Fatalf("new step: %v %+v %v", mode, status, err)
	}
	for _, state := range []string{Pending, Running, Failed, RecoveryRequired, Applied, "future"} {
		for _, changed := range []bool{false, true} {
			prior := JournalEntry{step.Checksum, state}
			if changed {
				prior.Checksum = strings.Repeat("b", 64)
			}
			mode, status, err := Decide(step, &prior)
			switch {
			case changed:
				if mode != Refuse || status != (Status{RecoveryRequired, "CHECKSUM_MISMATCH", "migration_checksum_mismatch"}) || !errors.Is(err, ErrChecksumChanged) {
					t.Fatalf("checksum drift accepted in %s: %+v %v", state, status, err)
				}
			case state == Applied:
				if mode != Skip || err != nil {
					t.Fatalf("applied step not skipped: %v %v", mode, err)
				}
			case state == "future":
				if mode != Refuse || status != (Status{RecoveryRequired, "STATE_INVALID", "migration_state_invalid"}) || !errors.Is(err, ErrInvalidState) {
					t.Fatalf("unknown state accepted: %+v %v", status, err)
				}
			default:
				if mode != Retry || status != (Status{State: Running, Compatibility: Compatible}) || err != nil {
					t.Fatalf("retriable state %s: %+v %v", state, status, err)
				}
			}
		}
	}
	if Finished(nil).State != Applied || Finished(errors.New("fixture")).ErrorCode != "component_migration_failed" || FailedPostcondition().Compatibility != "POSTCONDITION_FAILED" {
		t.Fatal("migration completion status changed")
	}
}

func TestExecuteDoesNotPublishAfterFailedFinalization(t *testing.T) {
	failed := errors.New("checkpoint write failed")
	step := Step{OwnerID: "fixture"}
	admit := func(got Step) (bool, error) { return got == step, nil }
	if applied, runErr, admissionErr := Execute(step, admit, func(Step, error) error { return failed }, nil, nil, nil); applied || !errors.Is(runErr, failed) || admissionErr != nil {
		t.Fatalf("failed finalization looked applied: %t %v %v", applied, runErr, admissionErr)
	}
	neverFinish := func(Step, error) error { t.Fatal("skipped step was finalized"); return nil }
	if applied, runErr, admissionErr := Execute(step, func(Step) (bool, error) { return false, nil }, neverFinish, nil, func() error { return failed }, func(Step) error { return nil }); applied || !errors.Is(runErr, failed) || admissionErr != nil {
		t.Fatalf("failed postcondition looked applied: %t %v %v", applied, runErr, admissionErr)
	}
}

func TestExecuteRejectsIncompleteJournalBeforeAdmission(t *testing.T) {
	step := Step{OwnerID: "fixture", StepID: "component-schema:1", Checksum: strings.Repeat("a", 64)}
	for _, missing := range []string{"admission", "finalization", "postcondition recorder"} {
		t.Run(missing, func(t *testing.T) {
			begin := func(Step) (bool, error) { t.Fatal("incomplete journal admitted work"); return true, nil }
			finish := func(Step, error) error { t.Fatal("incomplete journal finalized work"); return nil }
			work := func() error { t.Fatal("incomplete journal ran work"); return nil }
			var validate func() error
			switch missing {
			case "admission":
				begin = nil
			case "finalization":
				finish = nil
			case "postcondition recorder":
				validate = work
			}
			applied, runErr, admissionErr := Execute(step, begin, finish, work, validate, nil)
			if applied || runErr != nil || !errors.Is(admissionErr, errMissingJournal) {
				t.Fatalf("incomplete journal looked applied: %t %v %v", applied, runErr, admissionErr)
			}
		})
	}
}
