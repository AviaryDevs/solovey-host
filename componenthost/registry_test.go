package componenthost

import (
	"errors"
	"fmt"
	"testing"

	"github.com/AviaryDevs/solovey-host/componenthost/manifest"
)

func TestRegistryComponentsAreSortedAndUnique(t *testing.T) {
	var r Registry[string]
	bind := func(m manifest.Manifest) (string, error) { return m.ID, nil }
	for _, id := range []string{"fixture-beta", "fixture-alpha"} {
		if err := r.Register(registrationFixture(id), bind); err != nil {
			t.Fatal(err)
		}
	}
	for _, list := range [][]Registration[string]{r.All(), r.ByID([]string{"fixture-beta", "fixture-alpha", "fixture-alpha", "absent"})} {
		if len(list) != 2 || list[0].Manifest.ID != "fixture-alpha" || list[1].Value != "fixture-beta" {
			t.Fatalf("registry not sorted and unique: %+v", list)
		}
	}
	if err := r.Register(registrationFixture("fixture-beta"), func(manifest.Manifest) (string, error) { t.Fatal("duplicate reached admission"); return "", nil }); err == nil {
		t.Fatal("duplicate registration accepted")
	}
}

func TestRegistryAdmissionRunsBeforePublishingAndKeepsBound(t *testing.T) {
	var r Registry[int]
	bindErr := errors.New("product binding refused")
	if err := r.Register(registrationFixture("failed"), func(manifest.Manifest) (int, error) { return 0, bindErr }); !errors.Is(err, bindErr) {
		t.Fatal(err)
	}
	if _, ok := r.Lookup("failed"); ok {
		t.Fatal("unadmitted owner was published")
	}
	calls := 0
	bind := func(manifest.Manifest) (int, error) { calls++; return calls, nil }
	if err := r.Register(registrationFixture("bad id"), bind); err == nil || calls != 0 {
		t.Fatal("invalid id crossed admission")
	}
	for i := range MaxRegisteredComponents {
		if err := r.Register(registrationFixture(fmt.Sprintf("fixture-%d", i)), bind); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Register(registrationFixture("overflow"), bind); err == nil || calls != MaxRegisteredComponents {
		t.Fatal("capacity was bypassed")
	}
}

func TestRegistrySnapshotsDoNotMutateDescriptorOrBindingIdentity(t *testing.T) {
	var r Registry[*int]
	item := registrationFixture("owner")
	item.TokenScopes = []string{"read"}
	item.Database.Tables = []string{"owner_table"}
	item.HostAPI = &manifest.HostAPI{Version: manifest.HostAPIV1, Lifecycle: []string{manifest.PortScheduler}}
	instance := new(int)
	if err := r.Register(item, func(m manifest.Manifest) (*int, error) { m.TokenScopes[0] = "altered"; return instance, nil }); err != nil {
		t.Fatal(err)
	}
	item.HostAPI.Lifecycle[0] = manifest.PortOutboundHTTP
	item.Database.Tables[0] = "altered"
	first, _ := r.Lookup(item.ID)
	first.Manifest.HostAPI.Lifecycle[0] = manifest.PortOutboundHTTP
	first.Manifest.TokenScopes[0] = "altered"
	next, ok := r.Lookup(item.ID)
	if !ok || next.Value != instance || next.Manifest.TokenScopes[0] != "read" || next.Manifest.Database.Tables[0] != "owner_table" || next.Manifest.HostAPI.Lifecycle[0] != manifest.PortScheduler {
		t.Fatalf("registration state changed: %+v", next)
	}
}

func registrationFixture(id string) manifest.Manifest {
	return manifest.Manifest{ID: id, Name: id, Delivery: manifest.DeliveryInProcess}
}
