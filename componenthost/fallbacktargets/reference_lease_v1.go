package fallbacktargets

import (
	"context"
	"errors"
	"sync"
	"time"
)

const LeaseSchemaV1 = "solovey-ui/fallback-target-lease/v1"

// MaxReferenceLeases is shared by in-process and durable lease stores.
const MaxReferenceLeases = 4096

type TargetReferenceV1 struct {
	ProviderID              string `json:"providerId"`
	TargetID                string `json:"targetId"`
	PublishRevision         string `json:"publishRevision"`
	ContentDigest           string `json:"contentDigest"`
	ApprovedLocalEndpointID string `json:"approvedLocalEndpointId"`
	ProviderHealthRevision  string `json:"providerHealthRevision"`
}

type ReferenceLeaseV1 struct {
	Schema                  string   `json:"schema"`
	LeaseID                 string   `json:"leaseId"`
	HolderID                string   `json:"holderId"`
	ProviderID              string   `json:"providerId"`
	TargetID                string   `json:"targetId"`
	PublishRevision         string   `json:"publishRevision"`
	ContentDigest           string   `json:"contentDigest"`
	ApprovedLocalEndpointID string   `json:"approvedLocalEndpointId"`
	ProviderHealthRevision  string   `json:"providerHealthRevision"`
	IssuedAt                int64    `json:"issuedAt"`
	RenewedAt               int64    `json:"renewedAt"`
	ExpiresAt               int64    `json:"expiresAt"`
	ReleasedAt              int64    `json:"releasedAt,omitempty"`
	State                   string   `json:"state"`
	ReasonCodes             []string `json:"reasonCodes,omitempty"`
}

func (l ReferenceLeaseV1) Fresh(now time.Time) bool {
	return l.Validate(now) == nil && l.State == "ACTIVE" && l.ExpiresAt > now.UTC().Unix() && l.ReleasedAt == 0
}

func (l ReferenceLeaseV1) Validate(_ time.Time) error {
	if l.Schema != LeaseSchemaV1 || !validOpaqueID(l.LeaseID, 128) || !validOpaqueID(l.HolderID, 128) || l.IssuedAt <= 0 || l.RenewedAt < l.IssuedAt || l.ExpiresAt < l.RenewedAt || !validLeaseReasons(l.ReasonCodes) {
		return errors.New("fallback lease contract is invalid")
	}
	ref := TargetReferenceV1{
		ProviderID: l.ProviderID, TargetID: l.TargetID, PublishRevision: l.PublishRevision,
		ContentDigest: l.ContentDigest, ApprovedLocalEndpointID: l.ApprovedLocalEndpointID,
		ProviderHealthRevision: l.ProviderHealthRevision,
	}
	if err := ref.Validate(); err != nil {
		return err
	}
	switch l.State {
	case "ACTIVE":
		if l.ReleasedAt != 0 {
			return errors.New("active fallback lease has a release time")
		}
	case "STALE":
	case "RELEASED":
		if l.ReleasedAt <= 0 || l.ExpiresAt > l.ReleasedAt {
			return errors.New("released fallback lease time is invalid")
		}
	default:
		return errors.New("fallback lease state is invalid")
	}
	return nil
}

func (ref TargetReferenceV1) Validate() error {
	if !validOpaqueID(ref.ProviderID, 128) || !validOpaqueID(ref.TargetID, 128) || !validOpaqueID(ref.PublishRevision, 128) || !isSHA256(ref.ContentDigest) || !validOpaqueID(ref.ApprovedLocalEndpointID, 128) || !validOpaqueID(ref.ProviderHealthRevision, 128) {
		return errors.New("fallback target reference is invalid")
	}
	return nil
}

func validLeaseReasons(values []string) bool {
	if len(values) > 32 {
		return false
	}
	for _, value := range values {
		if !validOpaqueID(value, 64) {
			return false
		}
	}
	return true
}

type LeaseStore interface {
	SaveLease(context.Context, ReferenceLeaseV1) error
	LoadLease(context.Context, string) (ReferenceLeaseV1, error)
}

type MemoryStore struct {
	mu     sync.Mutex
	leases map[string]ReferenceLeaseV1
}

func NewMemoryStore() *MemoryStore { return &MemoryStore{leases: make(map[string]ReferenceLeaseV1)} }
func (s *MemoryStore) SaveLease(_ context.Context, value ReferenceLeaseV1) error {
	if s == nil {
		return errors.New("lease store unavailable")
	}
	if err := value.Validate(time.Now().UTC()); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.leases[value.LeaseID]; !exists && len(s.leases) >= MaxReferenceLeases {
		return errors.New("fallback_target_lease_capacity_exceeded")
	}
	s.leases[value.LeaseID] = value
	return nil
}
func (s *MemoryStore) LoadLease(_ context.Context, id string) (ReferenceLeaseV1, error) {
	if s == nil {
		return ReferenceLeaseV1{}, errors.New("lease store unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.leases[id]
	if !ok {
		return ReferenceLeaseV1{}, errors.New("fallback_target_lease_missing")
	}
	return value, nil
}
