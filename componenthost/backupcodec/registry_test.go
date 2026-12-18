package backupcodec

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestRegistryRejectsDuplicateAndUnregistersExactlyOnce(t *testing.T) {
	var registry Registry[string, struct{}, struct{}]
	codec := func(string) bool { return true }
	unregister, err := registry.RegisterExport("owner", codec, struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	unregister()
	unregister()
	replacement, err := registry.RegisterExport("owner", codec, struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(replacement)
	if _, err := registry.RegisterExport("owner", codec, struct{}{}); err == nil {
		t.Fatal("duplicate export codec registration was accepted")
	}
}

func TestImportPassphraseFieldsFollowCodecLifecycle(t *testing.T) {
	var registry Registry[string, struct{}, struct{}]
	newCodec := func(fields ...string) ImportCodec[struct{}] {
		return ImportCodec[struct{}]{
			HeaderBytes:      1,
			PassphraseFields: fields,
			Match:            func(header []byte) bool { return bytes.Equal(header, []byte("x")) },
		}
	}
	unregisterA, err := registry.RegisterImport("a", newCodec("ownerPassphrase", "sharedPassphrase"))
	if err != nil {
		t.Fatal(err)
	}
	unregisterB, err := registry.RegisterImport("b", newCodec("sharedPassphrase", "secondPassphrase"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := registry.ImportPassphraseFields(), []string{"ownerPassphrase", "secondPassphrase", "sharedPassphrase"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("passphrase fields = %v, want %v", got, want)
	}
	unregisterA()
	if got, want := registry.ImportPassphraseFields(), []string{"secondPassphrase", "sharedPassphrase"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("passphrase fields after unregister = %v, want %v", got, want)
	}
	unregisterB()
}

func TestImportPassphraseFieldsRejectInvalidDeclarations(t *testing.T) {
	var registry Registry[string, struct{}, struct{}]
	for _, fields := range [][]string{{"not-valid"}, {"duplicate", "duplicate"}} {
		if _, err := registry.RegisterImport("invalid", ImportCodec[struct{}]{
			HeaderBytes:      1,
			PassphraseFields: fields,
			Match:            func([]byte) bool { return true },
		}); err == nil {
			t.Fatalf("invalid passphrase fields %v were accepted", fields)
		}
	}
}

func TestSelectionFailsClosedOnAmbiguousOrPanickingCodec(t *testing.T) {
	var registry Registry[string, struct{}, struct{}]
	unregisterOne, err := registry.RegisterExport("one", func(string) bool { return true }, struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	unregisterTwo, err := registry.RegisterExport("two", func(string) bool { return true }, struct{}{})
	if err != nil {
		unregisterOne()
		t.Fatal(err)
	}
	if _, _, _, err := registry.SelectedExport(""); err == nil {
		t.Fatal("ambiguous export codec authority was selected")
	}
	unregisterTwo()
	unregisterOne()
	unregisterPanic, err := registry.RegisterExport("panic", func(string) bool { panic("secret") }, struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unregisterPanic)
	if _, _, _, err := registry.SelectedExport(""); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("panicking selector was not contained: %v", err)
	}
}

func TestStaleCodecCleanupDoesNotRemoveReplacement(t *testing.T) {
	var registry Registry[string, struct{}, struct{}]
	codec := func(string) bool { return true }
	cleanupOld, err := registry.RegisterExport("owner", codec, struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	cleanupOld()
	cleanupNew, err := registry.RegisterExport("owner", codec, struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanupNew)
	cleanupOld()
	if _, _, ok, err := registry.SelectedExport(""); err != nil || !ok {
		t.Fatal("stale cleanup removed a newer codec registration")
	}
}
