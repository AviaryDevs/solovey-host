package resources

import (
	"context"
	"testing"
	"time"
)

type interceptionProviderFixture struct {
	id   string
	fact InterceptionInboundFactV1
}

func (p interceptionProviderFixture) ProviderID() string { return p.id }
func (p interceptionProviderFixture) InterceptionFactsV1(context.Context, time.Time) ([]InterceptionInboundFactV1, error) {
	return []InterceptionInboundFactV1{p.fact}, nil
}
func (interceptionProviderFixture) AcquireInterceptionLease(context.Context, AcquireInterceptionLeaseRequestV1) (InterceptionLeaseV1, error) {
	return InterceptionLeaseV1{}, nil
}
func (interceptionProviderFixture) FenceInterceptionLease(context.Context, MutateInterceptionLeaseRequestV1) (InterceptionLeaseV1, error) {
	return InterceptionLeaseV1{}, nil
}
func (interceptionProviderFixture) ActivateInterceptionLease(context.Context, MutateInterceptionLeaseRequestV1) (InterceptionLeaseV1, error) {
	return InterceptionLeaseV1{}, nil
}
func (interceptionProviderFixture) RenewInterceptionLease(context.Context, MutateInterceptionLeaseRequestV1) (InterceptionLeaseV1, error) {
	return InterceptionLeaseV1{}, nil
}
func (interceptionProviderFixture) ReleaseInterceptionLease(context.Context, ReleaseInterceptionLeaseRequestV1) (InterceptionLeaseV1, error) {
	return InterceptionLeaseV1{}, nil
}
func (interceptionProviderFixture) GetInterceptionLease(context.Context, GetInterceptionLeaseRequestV1) (InterceptionLeaseV1, error) {
	return InterceptionLeaseV1{}, nil
}
func (interceptionProviderFixture) ListInterceptionLeases(context.Context, ListInterceptionLeasesRequestV1) ([]InterceptionLeaseV1, error) {
	return nil, nil
}

func TestInterceptionRegistryResolvesOnlyExactCurrentRevision(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	fact := interceptionFactFixture(t, now)
	registry := NewInterceptionRegistryV1()
	stop, err := registry.Register(interceptionProviderFixture{id: "core", fact: fact})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	defer stop()
	reference, err := ReferenceInterceptionV1(fact, now)
	if err != nil {
		t.Fatalf("reference: %v", err)
	}
	if _, err := registry.ResolveV1(context.Background(), reference, now); err != nil {
		t.Fatalf("resolve exact reference: %v", err)
	}
	reference.RuntimeRevision = Revision("stale")
	reference.CanonicalReferenceRevision = ""
	reference.CanonicalReferenceRevision = Revision(reference)
	if _, err := registry.ResolveV1(context.Background(), reference, now); err == nil {
		t.Fatal("stale runtime reference resolved")
	}
}
