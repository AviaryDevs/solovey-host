package backupcodec

import (
	"errors"
	"testing"
)

func TestMatchingImportBoundsHeaderAndRejectsAmbiguity(t *testing.T) {
	var registry Registry[string, struct{}, string]
	codec := ImportCodec[string]{HeaderBytes: 4, PassphraseFields: []string{"passphrase"}, Codec: "fixture", Match: func(header []byte) bool { return string(header) == "test" }}
	remove, err := registry.RegisterImport("fixture", codec)
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	if _, _, ok, err := registry.MatchingImport([]byte("tes")); ok || err != nil {
		t.Fatal("accepted a partial header")
	}
	name, chosen, ok, err := registry.MatchingImport([]byte("test and body"))
	if err != nil || !ok || name != "fixture" || chosen.Codec != "fixture" || registry.MaxImportHeaderBytes() != 4 {
		t.Fatal("did not match the bounded header", err)
	}
	chosen.PassphraseFields[0] = "other"
	if registry.ImportPassphraseFields()[0] != "passphrase" {
		t.Fatal("selection leaked mutable registration fields")
	}
	stop, err := registry.RegisterImport("second", codec)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := registry.MatchingImport([]byte("test")); ok || !errors.Is(err, ErrAmbiguous) {
		t.Fatal("ambiguous import accepted", err)
	}
	stop()
	codec.Match = func([]byte) bool { panic("private") }
	if _, err := registry.RegisterImport("second", codec); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := registry.MatchingImport([]byte("test")); ok || !errors.Is(err, ErrSelection) {
		t.Fatal("panic was not contained", err)
	}
}
