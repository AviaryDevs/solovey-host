package health

import (
	"testing"

	hostresources "github.com/AviaryDevs/solovey-host/componenthost/resources"
)

func TestInterceptionProbeRequiresFreshRequestResponseAndAllSafetyDimensions(t *testing.T) {
	for name, mutate := range map[string]func(*InterceptionProbeObservationV1){
		"pre_marker": func(value *InterceptionProbeObservationV1) { value.StartedAt -= 10 },
		"send_only":  func(value *InterceptionProbeObservationV1) { value.ResponseReceived = false },
		"wrong_sink": func(value *InterceptionProbeObservationV1) { value.WrongSinkUntouched = false },
		"destination": func(value *InterceptionProbeObservationV1) {
			value.OriginalDestinationPreserved = false
		},
		"source":     func(value *InterceptionProbeObservationV1) { value.SourcePreserved = false },
		"management": func(value *InterceptionProbeObservationV1) { value.ManagementPreserved = false },
		"udp_expiry": func(value *InterceptionProbeObservationV1) { value.BoundedFlowExpired = false },
		"generation": func(value *InterceptionProbeObservationV1) { value.RuntimeGeneration = hostresources.Revision("old") },
		"challenge":  func(value *InterceptionProbeObservationV1) { value.Challenge = "replayed" },
	} {
		t.Run(name, func(t *testing.T) {
			registry := NewInterceptionProbeRegistryV1()
			if _, err := registry.Register(interceptionProbeFixture{id: "probe", mutate: mutate}); err != nil {
				t.Fatal(err)
			}
			if _, err := registry.Probe(t.Context(), interceptionProbeRequestFixture()); err == nil {
				t.Fatal("unsafe observation passed")
			}
		})
	}
}

func TestInterceptionProbeRejectsAbsentAndAmbiguousProviders(t *testing.T) {
	request := interceptionProbeRequestFixture()
	registry := NewInterceptionProbeRegistryV1()
	if _, err := registry.Probe(t.Context(), request); err == nil {
		t.Fatal("absent probe provider passed")
	}
	if _, err := registry.Register(interceptionProbeFixture{id: "probe-a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(interceptionProbeFixture{id: "probe-b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Probe(t.Context(), request); err == nil {
		t.Fatal("ambiguous probe providers passed")
	}
}

func TestInterceptionProbeAcceptsExactPostMarkerUDPTransaction(t *testing.T) {
	registry := NewInterceptionProbeRegistryV1()
	if _, err := registry.Register(interceptionProbeFixture{id: "probe"}); err != nil {
		t.Fatal(err)
	}
	observation, err := registry.Probe(t.Context(), interceptionProbeRequestFixture())
	if err != nil || !observation.ResponseReceived || !observation.BoundedFlowExpired {
		t.Fatalf("observation=%#v err=%v", observation, err)
	}
}
