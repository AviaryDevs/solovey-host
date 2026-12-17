package resources

import (
	"context"
	"testing"
	"time"
)

type transportProviderFixture struct {
	id    string
	facts []InboundTransportCapabilityV2
}

func (p transportProviderFixture) ProviderID() string { return p.id }
func (p transportProviderFixture) InboundTransportCapabilitiesV2(context.Context, time.Time) ([]InboundTransportCapabilityV2, error) {
	return p.facts, nil
}

func TestInboundTransportRegistryDeterministicBoundedAndFailClosed(t *testing.T) {
	now := time.Unix(1000, 0)
	first := validTransportFact(now, "core:inbound:2")
	second := validTransportFact(now, "core:inbound:1")
	registry := NewInboundTransportRegistryV2()
	unregister, err := registry.Register(transportProviderFixture{id: "provider", facts: []InboundTransportCapabilityV2{first, second}})
	if err != nil {
		t.Fatal(err)
	}
	facts, err := registry.Facts(context.Background(), now)
	if err != nil || len(facts) != 2 || facts[0].ResourceID != "core:inbound:1" {
		t.Fatalf("facts=%#v err=%v", facts, err)
	}
	unregister()
	facts, err = registry.Facts(context.Background(), now)
	if err != nil || len(facts) != 0 {
		t.Fatalf("post unregister=%#v %v", facts, err)
	}
	bad := validTransportFact(now, "core:inbound:bad")
	bad.ActionableDirectUDPSocket = true
	bad.EffectiveNetworks = []Network{NetworkTCP}
	bad = FinalizeInboundTransportCapabilityV2(bad)
	registry = NewInboundTransportRegistryV2()
	_, _ = registry.Register(transportProviderFixture{id: "provider", facts: []InboundTransportCapabilityV2{bad}})
	if _, err = registry.Facts(context.Background(), now); err == nil {
		t.Fatal("contradictory provider fact accepted")
	}
}
