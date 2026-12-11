package fallbacktargets

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestMemoryLeaseStoreCapsCardinality(t *testing.T) {
	store := NewMemoryStore()
	for index := 0; index < MaxReferenceLeases; index++ {
		lease := ReferenceLeaseV1{Schema: LeaseSchemaV1, LeaseID: fmt.Sprintf("lease:%d", index), HolderID: fmt.Sprintf("decision:%d", index), ProviderID: "fixture-provider", TargetID: "site:1", PublishRevision: "publish-1", ContentDigest: strings.Repeat("a", 64), ApprovedLocalEndpointID: "endpoint:1", ProviderHealthRevision: "health-1", IssuedAt: 1, RenewedAt: 1, ExpiresAt: 2, State: "ACTIVE"}
		if err := store.SaveLease(context.Background(), lease); err != nil {
			t.Fatalf("save lease %d: %v", index, err)
		}
	}
	overflow := ReferenceLeaseV1{Schema: LeaseSchemaV1, LeaseID: "lease:overflow", HolderID: "decision:overflow", ProviderID: "fixture-provider", TargetID: "site:1", PublishRevision: "publish-1", ContentDigest: strings.Repeat("a", 64), ApprovedLocalEndpointID: "endpoint:1", ProviderHealthRevision: "health-1", IssuedAt: 1, RenewedAt: 1, ExpiresAt: 2, State: "ACTIVE"}
	if err := store.SaveLease(context.Background(), overflow); err == nil {
		t.Fatal("lease store exceeded its hard cardinality cap")
	}
}
