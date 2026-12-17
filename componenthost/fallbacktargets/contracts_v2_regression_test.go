package fallbacktargets

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type inventoryBudgetProvider struct {
	providerV2Stub
	onInventory func()
}

func (p inventoryBudgetProvider) InventoryV2(context.Context, InventoryV2Request) (InventoryV2Result, *ProviderContractError) {
	p.onInventory()
	return InventoryV2Result{}, nil
}

func TestFallbackInventoryAndReservationsShareBoundAfterCancellation(t *testing.T) {
	waitForDrain := func() {
		t.Helper()
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for len(providerReadsV2) != 0 {
			select {
			case <-deadline.C:
				t.Fatal("provider calls did not drain")
			case <-tick.C:
			}
		}
	}
	waitForDrain()
	release := make(chan struct{})
	retire := sync.OnceFunc(func() { close(release) })
	t.Cleanup(func() { retire(); waitForDrain() })
	var started atomic.Int32
	for range MaxProvidersV2 {
		ctx, cancel := context.WithCancel(t.Context())
		r := NewRegistry()
		_, err := r.RegisterV2(&inventoryBudgetProvider{providerV2Stub: providerV2Stub{id: "budget"}, onInventory: func() {
			started.Add(1)
			cancel()
			<-release
		}})
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		got := r.SnapshotV2(ctx, time.Now())
		cancel()
		if len(got.Targets) != 0 || !slices.Equal(got.ReasonCodes, []string{"fallback_target_registry_v2_canceled"}) {
			t.Fatalf("canceled inventory published a result: %+v", got)
		}
	}
	if started.Load() != MaxProvidersV2 || len(providerReadsV2) != MaxProvidersV2 {
		t.Fatalf("did not retain the full provider budget: started=%d slots=%d", started.Load(), len(providerReadsV2))
	}
	r := NewRegistry()
	_, err := r.RegisterV2(&providerV2Stub{id: "reservations"})
	if err != nil {
		t.Fatal(err)
	}
	query := ListReservationsQueryV1{Limit: 1}
	got, err := r.ListReservationsV2(t.Context(), query)
	if err != nil || len(got.Reservations) != 0 || !slices.Equal(got.ReasonCodes, []string{"fallback_target_provider_v2_unavailable"}) {
		t.Fatalf("reservation reads bypassed the occupied budget: %+v %v", got, err)
	}
	retire()
	waitForDrain()
	if got, err := r.ListReservationsV2(t.Context(), query); err != nil || len(got.ReasonCodes) != 0 {
		t.Fatalf("provider capacity did not recover: %+v %v", got, err)
	}
}

func TestRegistryV2ReturnsCanonicalTargetOrdering(t *testing.T) {
	now := time.Unix(1_000, 0).UTC()
	target := validTargetV2(t, "provider", "target", "endpoint", now)
	target.Endpoint.ApplicationProtocols[0], target.Endpoint.ApplicationProtocols[1] = target.Endpoint.ApplicationProtocols[1], target.Endpoint.ApplicationProtocols[0]
	target.Endpoint.AcceptedServerNames[0], target.Endpoint.AcceptedServerNames[1] = target.Endpoint.AcceptedServerNames[1], target.Endpoint.AcceptedServerNames[0]
	if err := target.Validate(); err != nil {
		t.Fatalf("semantically canonical target should validate: %v", err)
	}
	registry := NewRegistry()
	if _, err := registry.RegisterV2(&providerV2Stub{id: "provider", inventory: InventoryV2Result{Targets: []FallbackTargetV2{target}}}); err != nil {
		t.Fatal(err)
	}
	snapshot := registry.SnapshotV2(context.Background(), now)
	if len(snapshot.Targets) != 1 || snapshot.Targets[0].Endpoint.ApplicationProtocols[0] != ApplicationProtocolHTTP11 || snapshot.Targets[0].Endpoint.AcceptedServerNames[0] != "example.com" {
		t.Fatalf("registry returned provider ordering instead of canonical ordering: %#v", snapshot.Targets)
	}
}

func reservationForProvider(t *testing.T, now time.Time, providerID, reservationID, holder string) ProviderTargetReservationV1 {
	t.Helper()
	reference, err := ReferenceV2FromTarget(validTargetV2(t, providerID, "target", "endpoint", now))
	if err != nil {
		t.Fatal(err)
	}
	return ProviderTargetReservationV1{
		Schema: ProviderTargetReservationSchemaV1, ReservationID: reservationID, ReservationRevision: "revision-1",
		HolderID: holder, Purpose: ReservationPurposeNativeFallback, ExactTargetReference: reference, State: ReservationActive,
		IssuedAt: now.Unix(), RenewedAt: now.Unix(), FreshnessExpiresAt: now.Add(5 * time.Minute).Unix(),
	}
}

func TestRegistryReservationQueryLimitAndFiltersAreEnforced(t *testing.T) {
	now := time.Unix(1_000, 0).UTC()
	registry := NewRegistry()
	for _, providerID := range []string{"provider-a", "provider-b"} {
		reservation := reservationForProvider(t, now, providerID, "reservation-"+providerID, "other-holder")
		if _, err := registry.RegisterV2(&providerV2Stub{id: providerID, reservations: ListReservationsResultV1{Reservations: []ProviderTargetReservationV1{reservation}}}); err != nil {
			t.Fatal(err)
		}
	}
	result, err := registry.ListReservationsV2(context.Background(), ListReservationsQueryV1{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Reservations) != 1 || !result.Truncated {
		t.Fatalf("global query limit not enforced: count=%d truncated=%v", len(result.Reservations), result.Truncated)
	}
	filtered, err := registry.ListReservationsV2(context.Background(), ListReservationsQueryV1{HolderID: "wanted-holder", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.Reservations) != 0 {
		t.Fatalf("provider result bypassed holder filter: %#v", filtered.Reservations)
	}
	if err := (ListReservationsQueryV1{Continuation: "provider-cursor", Limit: 1}).Validate(); err == nil {
		t.Fatal("provider-specific continuation accepted for aggregate query")
	}
}

func TestRegistryReservationProviderPaginationRoundTrips(t *testing.T) {
	now := time.Unix(1_000, 0).UTC()
	registry := NewRegistry()
	reservation := reservationForProvider(t, now, "provider", "reservation", "holder")
	if _, err := registry.RegisterV2(&providerV2Stub{id: "provider", reservations: ListReservationsResultV1{
		Reservations: []ProviderTargetReservationV1{reservation}, Continuation: "next-page", Truncated: true,
	}}); err != nil {
		t.Fatal(err)
	}
	result, err := registry.ListReservationsV2(context.Background(), ListReservationsQueryV1{ProviderID: "provider", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if result.Continuation != "next-page" || !result.Truncated {
		t.Fatalf("provider continuation was lost: %#v", result)
	}
}

func TestRegistryCancellationStopsProviderDispatch(t *testing.T) {
	now := time.Unix(1_000, 0).UTC()
	calls := 0
	registry := NewRegistry()
	if _, err := registry.RegisterV2(&providerV2Stub{id: "provider", inventoryCalls: &calls}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	snapshot := registry.SnapshotV2(ctx, now)
	if calls != 0 || !strings.Contains(strings.Join(snapshot.ReasonCodes, ","), "canceled") {
		t.Fatalf("canceled registry dispatched provider calls: calls=%d reasons=%v", calls, snapshot.ReasonCodes)
	}
}

func TestRegistryReasonTruncationIsOrderIndependent(t *testing.T) {
	forward := make([]string, MaxReasonCodesV2+1)
	for index := range forward {
		forward[index] = fmt.Sprintf("reason-%02d", index)
	}
	reverse := append([]string(nil), forward...)
	for left, right := 0, len(reverse)-1; left < right; left, right = left+1, right-1 {
		reverse[left], reverse[right] = reverse[right], reverse[left]
	}
	if left, right := strings.Join(canonicalRegistryReasonsV2(forward), ","), strings.Join(canonicalRegistryReasonsV2(reverse), ","); left != right {
		t.Fatalf("bounded reason set depends on provider order:\n%s\n%s", left, right)
	}
}
