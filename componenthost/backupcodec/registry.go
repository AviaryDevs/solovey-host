// Package backupcodec selects registered backup codecs without depending on
// consumer request handling, status codes or backup storage.
package backupcodec

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
	ErrAmbiguous = errors.New("backup_codec_ambiguous")
	ErrSelection = errors.New("backup_codec_failed")
)

const (
	maxCodecs                 = 64
	maxImportPassphraseFields = 8
	maxImportFieldNameBytes   = 64
	maxImportHeaderBytes      = 4096
	maxImportFieldsTotal      = 64
)

// Registry accepts caller-owned codecs and a typed export selection input.
// Its zero value is ready to use. Callbacks run outside the registration lock.
type Registry[C, E, I any] struct {
	mu      sync.RWMutex
	exports map[string]exportEntry[C, E]
	imports map[string]importEntry[I]
}

type exportEntry[C, E any] struct {
	selected func(C) bool
	codec    E
}

type ImportCodec[I any] struct {
	HeaderBytes      int
	PassphraseFields []string
	Match            func([]byte) bool
	Codec            I
}

type importEntry[I any] struct{ codec ImportCodec[I] }

func (r *Registry[C, E, I]) RegisterExport(name string, selected func(C) bool, codec E) (func(), error) {
	if !validCodecName(name) || selected == nil {
		return nil, fmt.Errorf("backup export codec %q is incomplete", name)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.exports[name]; exists {
		return nil, fmt.Errorf("backup export codec %q already registered", name)
	}
	if len(r.exports) >= maxCodecs {
		return nil, errors.New("backup export codec capacity exceeded")
	}
	if r.exports == nil {
		r.exports = make(map[string]exportEntry[C, E])
	}
	r.exports[name] = exportEntry[C, E]{selected, codec}
	return r.unregister(func() { delete(r.exports, name) }), nil
}

func (r *Registry[C, E, I]) RegisterImport(name string, codec ImportCodec[I]) (func(), error) {
	if !validCodecName(name) || codec.HeaderBytes <= 0 || codec.HeaderBytes > maxImportHeaderBytes || codec.Match == nil {
		return nil, fmt.Errorf("backup import codec %q is incomplete", name)
	}
	fields, err := normalizedPassphraseFields(name, codec.PassphraseFields)
	if err != nil {
		return nil, err
	}
	codec.PassphraseFields = fields
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.imports[name]; exists {
		return nil, fmt.Errorf("backup import codec %q already registered", name)
	}
	if len(r.imports) >= maxCodecs {
		return nil, errors.New("backup import codec capacity exceeded")
	}
	unique := make(map[string]struct{})
	for _, entry := range r.imports {
		for _, field := range entry.codec.PassphraseFields {
			unique[field] = struct{}{}
		}
	}
	for _, field := range fields {
		unique[field] = struct{}{}
	}
	if len(unique) > maxImportFieldsTotal {
		return nil, errors.New("backup import passphrase field capacity exceeded")
	}
	if r.imports == nil {
		r.imports = make(map[string]importEntry[I])
	}
	r.imports[name] = importEntry[I]{codec}
	return r.unregister(func() { delete(r.imports, name) }), nil
}

func (r *Registry[C, E, I]) unregister(remove func()) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			remove()
		})
	}
}

type named[T any] struct {
	name  string
	value T
}

func snapshot[T any](mu *sync.RWMutex, get func() map[string]T) []named[T] {
	mu.RLock()
	entries := get()
	result := make([]named[T], 0, len(entries))
	for name, value := range entries {
		result = append(result, named[T]{name, value})
	}
	mu.RUnlock()
	sort.Slice(result, func(i, j int) bool { return result[i].name < result[j].name })
	return result
}

func selectCodec[T any](entries []named[T], match func(T) bool) (selected named[T], found bool, err error) {
	var zero named[T]
	defer func() {
		if recover() != nil {
			selected, found, err = zero, false, ErrSelection
		}
	}()
	for _, entry := range entries {
		if !match(entry.value) {
			continue
		}
		if found {
			return zero, false, ErrAmbiguous
		}
		selected, found = entry, true
	}
	return selected, found, nil
}

func (r *Registry[C, E, I]) SelectedExport(input C) (string, E, bool, error) {
	entries := snapshot(&r.mu, func() map[string]exportEntry[C, E] { return r.exports })
	selected, found, err := selectCodec(entries, func(entry exportEntry[C, E]) bool { return entry.selected(input) })
	return selected.name, selected.value.codec, found, err
}

func (r *Registry[C, E, I]) importSnapshot() []named[importEntry[I]] {
	return snapshot(&r.mu, func() map[string]importEntry[I] { return r.imports })
}

func (r *Registry[C, E, I]) MatchingImport(header []byte) (string, ImportCodec[I], bool, error) {
	selected, found, err := selectCodec(r.importSnapshot(), func(entry importEntry[I]) bool {
		n := entry.codec.HeaderBytes
		return len(header) >= n && entry.codec.Match(header[:n])
	})
	codec := selected.value.codec
	codec.PassphraseFields = append([]string(nil), codec.PassphraseFields...)
	return selected.name, codec, found, err
}

func (r *Registry[C, E, I]) MaxImportHeaderBytes() int {
	result := 0
	for _, entry := range r.importSnapshot() {
		result = max(result, entry.value.codec.HeaderBytes)
	}
	return result
}

func (r *Registry[C, E, I]) ImportPassphraseFields() []string {
	unique := make(map[string]struct{})
	for _, entry := range r.importSnapshot() {
		for _, field := range entry.value.codec.PassphraseFields {
			unique[field] = struct{}{}
		}
	}
	fields := make([]string, 0, len(unique))
	for field := range unique {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	return fields
}

func validCodecName(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	for _, character := range value {
		if character >= 'a' && character <= 'z' || character >= '0' && character <= '9' || character == '-' {
			continue
		}
		return false
	}
	return true
}

func normalizedPassphraseFields(codecName string, fields []string) ([]string, error) {
	if len(fields) > maxImportPassphraseFields {
		return nil, fmt.Errorf("backup import codec %q declares too many passphrase fields", codecName)
	}
	normalized := make([]string, 0, len(fields))
	seen := map[string]struct{}{}
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if !validImportFieldName(field) {
			return nil, fmt.Errorf("backup import codec %q has invalid passphrase field %q", codecName, field)
		}
		if _, exists := seen[field]; exists {
			return nil, fmt.Errorf("backup import codec %q repeats passphrase field %q", codecName, field)
		}
		seen[field] = struct{}{}
		normalized = append(normalized, field)
	}
	sort.Strings(normalized)
	return normalized, nil
}

func validImportFieldName(field string) bool {
	if len(field) == 0 || len(field) > maxImportFieldNameBytes {
		return false
	}
	for index, value := range []byte(field) {
		if value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || index > 0 && value >= '0' && value <= '9' {
			continue
		}
		return false
	}
	return true
}
