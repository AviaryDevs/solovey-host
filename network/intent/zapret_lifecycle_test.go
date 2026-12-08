package intent

import "testing"

func TestZapretManagedFailureScope(t *testing.T) {
	for _, test := range []struct {
		scope ZapretManagedScope
		want  bool
	}{
		{ZapretManagedScope{LocalDirect: true}, true},
		{ZapretManagedScope{}, false},
		{ZapretManagedScope{LocalDirect: true, TUN: true}, false},
		{ZapretManagedScope{LocalDirect: true, DNS: true}, false},
		{ZapretManagedScope{LocalDirect: true, NeedsReturn: true}, false},
	} {
		if got := test.scope.AllowsManagedFailure(); got != test.want {
			t.Errorf("%+v admitted=%v, want %v", test.scope, got, test.want)
		}
	}
}
