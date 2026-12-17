package componenthost

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"sync"

	"github.com/AviaryDevs/solovey-host/componenthost/manifest"
)

const MaxRegisteredComponents = 64

// Registration seals the compiled descriptor and the associated instance or
// composition binding. It confers neither installation nor activation.
type Registration[T any] struct {
	Manifest manifest.Manifest
	Value    T
}

// Registry owns the bounded, unique, deterministic component catalog. Each
// product holds its own instance and decides what actually links or activates.
// The zero value is an empty registry.
type Registry[T any] struct {
	mu         sync.RWMutex
	components map[string]Registration[T]
}

// Register validates and reserves one descriptor in the product catalog. Bind
// implements any product-specific admission before publication (for example,
// checking ports and admitting durable metadata). Bind runs under the registry
// lock and must not reenter it. Failed or panicking binds publish no entry.
func (r *Registry[T]) Register(item manifest.Manifest, bind func(manifest.Manifest) (T, error)) error {
	item = cloneManifest(item)
	if err := item.Validate(); err != nil {
		return err
	}
	if bind == nil {
		return errors.New("component binding is required")
	}
	item = item.Normalized()
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.components[item.ID]; exists {
		return fmt.Errorf("component %q already registered", item.ID)
	}
	if len(r.components) >= MaxRegisteredComponents {
		return errors.New("component registry capacity exceeded")
	}
	value, err := bind(cloneManifest(item))
	if err != nil {
		return err
	}
	if r.components == nil {
		r.components = make(map[string]Registration[T])
	}
	r.components[item.ID] = Registration[T]{Manifest: item, Value: value}
	return nil
}

func (r *Registry[T]) Lookup(id string) (Registration[T], bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	item, ok := r.components[id]
	item.Manifest = cloneManifest(item.Manifest)
	return item, ok
}

func (r *Registry[T]) All() []Registration[T]              { return r.selectIDs(nil, true) }
func (r *Registry[T]) ByID(ids []string) []Registration[T] { return r.selectIDs(ids, false) }

func (r *Registry[T]) selectIDs(ids []string, all bool) []Registration[T] {
	r.mu.RLock()
	defer r.mu.RUnlock()
	items := make([]Registration[T], 0, len(r.components))
	if all {
		for _, item := range r.components {
			items = append(items, item)
		}
	} else {
		seen := make(map[string]bool, min(len(ids), len(r.components)))
		for _, id := range ids {
			if item, ok := r.components[id]; ok && !seen[id] {
				seen[id] = true
				items = append(items, item)
			}
		}
	}
	for i := range items {
		items[i].Manifest = cloneManifest(items[i].Manifest)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Manifest.ID < items[j].Manifest.ID })
	return items
}

func cloneManifest(item manifest.Manifest) manifest.Manifest {
	item.HostAPI = item.HostAPI.Clone()
	item.TokenScopes = slices.Clone(item.TokenScopes)
	item.Actions = slices.Clone(item.Actions)
	item.Frontend.Entries = slices.Clone(item.Frontend.Entries)
	item.CLI.Entries = slices.Clone(item.CLI.Entries)
	item.Privileged.Entries = slices.Clone(item.Privileged.Entries)
	item.Database.Tables = slices.Clone(item.Database.Tables)
	item.Database.Secrets = slices.Clone(item.Database.Secrets)
	item.Database.Settings = slices.Clone(item.Database.Settings)
	item.Database.Files = slices.Clone(item.Database.Files)
	return item
}
