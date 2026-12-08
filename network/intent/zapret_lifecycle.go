package intent

// ZapretFailurePolicy applies to one admitted packet-path generation. The
// zero value preserves the retained-deny requirements of existing adapters.
type ZapretFailurePolicy string

const ZapretManagedLocalDirect ZapretFailurePolicy = "managed-local-direct"

// ZapretManagedScope describes the workload, not platform capability or
// authority. An adapter must independently observe and qualify its resources.
type ZapretManagedScope struct {
	LocalDirect bool
	TUN         bool
	DNS         bool
	NeedsReturn bool
}

// AllowsManagedFailure confines the recovery contract to explicitly selected
// local Direct sockets. Existing return hooks and other paths need their own
// failure qualification.
func (s ZapretManagedScope) AllowsManagedFailure() bool {
	return s.LocalDirect && !s.TUN && !s.DNS && !s.NeedsReturn
}
