package managementevidence

import (
	"context"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/AviaryDevs/solovey-host/componenthost/hostsurface"
	"github.com/AviaryDevs/solovey-host/componenthost/resources"
)

func TestEffectiveRecoveryFencesCurrentManagementEndpoint(t *testing.T) {
	now := time.Unix(10_000, 0).UTC()
	resource := resources.ProtectableResource{ID: "core:agent:admin", Kind: "agent", Owner: "agent", Protocol: "tcp", Listen: "127.0.0.1", Port: 2053,
		Capabilities: resources.ProtectableResourceCapabilities{ConfigRevision: digestFixture("configuration"), OwnerRevision: digestFixture("authority")}}
	endpoints := Endpoints([]resources.ProtectableResource{resource}, hostsurface.Snapshot{}, now, func(string) (resources.ManagementServiceKind, bool) { return resources.ManagementOtherAdmin, true })
	if len(endpoints) != 1 || !resources.ManagementEndpointCurrent(endpoints[0], now) {
		t.Fatalf("endpoint: %#v", endpoints)
	}
	proof := recoveryFixture(now)
	proof.EndpointID = endpoints[0].ID
	if got := Effective(proof, endpoints, now); got.VerificationState != "verified" || len(got.ReasonCodes) != 0 {
		t.Fatalf("matching evidence was rejected: %#v", got)
	}
	expired, consumed, old, ipv6 := proof, proof, proof, proof
	expired.ExpiresAt = now.Unix()
	consumed.ConsumedAt = now.Unix()
	old.ConfigurationRevision = digestFixture("old")
	ipv6.SourcePrefix = "2001:db8::/32"
	for _, tc := range []struct {
		name, reason string
		proof        resources.RecoveryPathV1
		endpoints    []resources.ManagementEndpointV1
	}{
		{"expired", "recovery_path_expired", expired, endpoints},
		{"consumed", "recovery_path_expired", consumed, endpoints},
		{"ambiguous", "management_endpoint_unavailable", proof, []resources.ManagementEndpointV1{endpoints[0], endpoints[0]}},
		{"changed revision", "management_endpoint_revision_changed", old, endpoints},
		{"wrong address family", "recovery_source_family_mismatch", ipv6, endpoints},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Effective(tc.proof, tc.endpoints, now); got.VerificationState == "verified" || !hasReason(got.ReasonCodes, tc.reason) {
				t.Fatalf("not fenced: %#v", got)
			}
		})
	}
}

type blockingEvidence struct {
	entered, release chan struct{}
	proof            resources.RecoveryPathV1
}

func (f blockingEvidence) ProviderID() string { return "blocked-provider" }
func (f blockingEvidence) RecoveryPaths(context.Context, time.Time) ([]resources.RecoveryPathV1, error) {
	close(f.entered)
	<-f.release
	return []resources.RecoveryPathV1{f.proof}, nil
}

func TestEvidenceSnapshotDiscardsCanceledOrUnregisteredCalls(t *testing.T) {
	for _, cancelRead := range []bool{true, false} {
		name := "unregistered"
		if cancelRead {
			name = "canceled"
		}
		t.Run(name, func(t *testing.T) {
			registry, now := NewEvidenceRegistry(), time.Unix(10_000, 0).UTC()
			registry.slots = make(chan struct{}, 1)
			f := blockingEvidence{make(chan struct{}), make(chan struct{}), recoveryFixture(now)}
			remove, err := registry.Register(f)
			if err != nil {
				t.Fatal(err)
			}
			var once sync.Once
			release := func() { once.Do(func() { close(f.release) }) }
			t.Cleanup(release)
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			returned := make(chan EvidenceSnapshot, 1)
			go func() { returned <- registry.Snapshot(ctx, now) }()
			select {
			case <-f.entered:
			case <-time.After(time.Second):
				t.Fatal("provider did not start")
			}
			if cancelRead {
				cancel()
			} else {
				remove()
				release()
			}
			select {
			case got := <-returned:
				assertUnavailable(t, got)
			case <-time.After(time.Second):
				t.Fatal("snapshot did not return")
			}
			remove()
			if _, err := registry.Register(evidenceFixture{id: "replacement", paths: []resources.RecoveryPathV1{recoveryFixture(now)}}); err != nil {
				t.Fatal(err)
			}
			if cancelRead {
				assertUnavailable(t, registry.Snapshot(context.Background(), now))
			}
			release()
			deadline := time.Now().Add(time.Second)
			for len(registry.slots) != 0 && time.Now().Before(deadline) {
				runtime.Gosched()
			}
			if got := registry.Snapshot(context.Background(), now); len(got.Paths) != 1 || len(got.ReasonCodes) != 0 {
				t.Fatalf("capacity did not recover: %#v", got)
			}
		})
	}
}

func assertUnavailable(t *testing.T, got EvidenceSnapshot) {
	t.Helper()
	if len(got.Paths) != 0 || !hasReason(got.ReasonCodes, "evidence_provider_unavailable") {
		t.Fatalf("unavailable provider returned evidence: %#v", got)
	}
}

func recoveryFixture(now time.Time) resources.RecoveryPathV1 {
	return resources.RecoveryPathV1{Schema: resources.RecoveryPathSchemaV1, ID: "proof", Kind: string(resources.ManagementOtherAdmin),
		EndpointID: "endpoint", PrincipalID: "principal", VerificationMethod: "provider_console", EvidenceProvider: "fixture",
		TargetOperation: "operation", IndependenceClass: "provider_control_plane", VerificationState: "verified", OperationBound: true,
		VerifiedAt: now.Add(-time.Second).Unix(), ExpiresAt: now.Add(time.Minute).Unix(), Revision: 1,
		SourceRevision: digestFixture("source"), ConfigurationRevision: digestFixture("configuration")}
}
