package health

import (
	"testing"

	hostresources "github.com/AviaryDevs/solovey-host/componenthost/resources"
)

func TestLocalProxyProbeAcceptsEveryExactProtocolAndUsesPerProtocolReplayKeys(t *testing.T) {
	registry := NewLocalProxyProbeRegistryV1()
	if _, err := registry.Register(&localProxyProbeFixture{}); err != nil {
		t.Fatal(err)
	}
	for _, protocol := range []hostresources.LocalProxyProtocolV1{
		hostresources.LocalProxyProtocolSOCKS4, hostresources.LocalProxyProtocolSOCKS5,
		hostresources.LocalProxyProtocolHTTPForward, hostresources.LocalProxyProtocolHTTPConnect,
	} {
		observation, err := registry.ProbeFresh(t.Context(), localProxyProbeRequestFixture(protocol))
		if err != nil || observation.Protocol != protocol || !observation.Passed {
			t.Fatalf("%s observation=%#v err=%v", protocol, observation, err)
		}
	}
}

func TestLocalProxyProbeRejectsDriftWrongResponderAndNonExactSink(t *testing.T) {
	for name, mutate := range map[string]func(LocalProxyProbeRequestV1, *LocalProxyProbeObservationV1){
		"pre marker": func(request LocalProxyProbeRequestV1, value *LocalProxyProbeObservationV1) {
			value.StartedUnixNano, value.CompletedUnixNano = request.NotBeforeUnixNano-1, request.NotBeforeUnixNano-1
		},
		"protocol drift": func(_ LocalProxyProbeRequestV1, value *LocalProxyProbeObservationV1) {
			value.Protocol = hostresources.LocalProxyProtocolHTTPConnect
		},
		"listener drift": func(_ LocalProxyProbeRequestV1, value *LocalProxyProbeObservationV1) {
			value.ListenerObservationRevision = hostresources.Revision("drift")
		},
		"wrong responder": func(_ LocalProxyProbeRequestV1, value *LocalProxyProbeObservationV1) {
			value.ResponderRevision = hostresources.Revision("wrong")
		},
		"non exact sink": func(_ LocalProxyProbeRequestV1, value *LocalProxyProbeObservationV1) {
			value.ExactSink = false
		},
	} {
		t.Run(name, func(t *testing.T) {
			registry := NewLocalProxyProbeRegistryV1()
			if _, err := registry.Register(&localProxyProbeFixture{mutate: mutate}); err != nil {
				t.Fatal(err)
			}
			if _, err := registry.ProbeFresh(t.Context(), localProxyProbeRequestFixture(hostresources.LocalProxyProtocolSOCKS5)); err == nil {
				t.Fatal("invalid observation was accepted")
			}
		})
	}
}

func TestLocalProxyProbeRejectsGenerationAndProofReplay(t *testing.T) {
	provider := &localProxyProbeFixture{}
	registry := NewLocalProxyProbeRegistryV1()
	if _, err := registry.Register(provider); err != nil {
		t.Fatal(err)
	}
	request := localProxyProbeRequestFixture(hostresources.LocalProxyProtocolSOCKS5)
	first, err := registry.ProbeFresh(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	provider.mutate = func(_ LocalProxyProbeRequestV1, value *LocalProxyProbeObservationV1) {
		value.Generation, value.ProbeID = first.Generation, first.ProbeID
		value.ResponderRevision = hostresources.Revision(struct{ Challenge, Probe, Sink string }{value.ChallengeRevision, value.ProbeID, value.SinkRevision})
	}
	if _, err := registry.ProbeFresh(t.Context(), request); err == nil {
		t.Fatal("replayed proof was accepted")
	}
}
