package health

import (
	"testing"

	hostresources "github.com/AviaryDevs/solovey-host/componenthost/resources"
)

func TestProtocolProbeFreshAcceptsOnlyPostMutationRequestResponse(t *testing.T) {
	for name, mutate := range map[string]func(ProtocolProbeRequestV1, *ProtocolProbeObservationV1){
		"pre-mutation observation": func(request ProtocolProbeRequestV1, value *ProtocolProbeObservationV1) {
			value.StartedUnixNano, value.CompletedUnixNano = request.NotBeforeUnixNano-1, request.NotBeforeUnixNano-1
		},
		"send only": func(_ ProtocolProbeRequestV1, value *ProtocolProbeObservationV1) { value.RequestResponse = false },
		"wrong responder": func(_ ProtocolProbeRequestV1, value *ProtocolProbeObservationV1) {
			value.ResponderRevision = hostresources.Revision("wrong")
		},
		"runtime drift": func(_ ProtocolProbeRequestV1, value *ProtocolProbeObservationV1) {
			value.RuntimeRevision = hostresources.Revision("drift")
		},
		"socket drift": func(_ ProtocolProbeRequestV1, value *ProtocolProbeObservationV1) {
			value.SocketRevision = hostresources.Revision("drift")
		},
		"contribution drift": func(_ ProtocolProbeRequestV1, value *ProtocolProbeObservationV1) {
			value.CompositionRevision = hostresources.Revision("drift")
		},
	} {
		t.Run(name, func(t *testing.T) {
			registry := NewProtocolProbeRegistryV1()
			_, err := registry.Register(&protocolProbeFixture{mutate: mutate})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = registry.ProbeFresh(t.Context(), protocolProbeRequestFixture()); err == nil {
				t.Fatal("invalid protocol observation was accepted")
			}
		})
	}
}

func TestProtocolProbeFreshRejectsGenerationAndResultReplay(t *testing.T) {
	provider := &protocolProbeFixture{}
	registry := NewProtocolProbeRegistryV1()
	if _, err := registry.Register(provider); err != nil {
		t.Fatal(err)
	}
	request := protocolProbeRequestFixture()
	first, err := registry.ProbeFresh(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	provider.mutate = func(_ ProtocolProbeRequestV1, value *ProtocolProbeObservationV1) {
		value.Generation = first.Generation
		value.ProbeID = first.ProbeID
		value.ResponderRevision = hostresources.Revision(struct{ Challenge, Probe string }{value.ChallengeRevision, value.ProbeID})
	}
	if _, err = registry.ProbeFresh(t.Context(), request); err == nil {
		t.Fatal("reused generation and result identity were accepted")
	}
}
