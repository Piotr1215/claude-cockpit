package main

// Source is the interface for all item sources.
// Sources fetch items from various backends (folders, sessions, Linear, GitHub, scripts, MCP).
type Source interface {
	// Name returns a human-readable name for this source.
	Name() string

	// Fetch retrieves all items from this source.
	// Returns an error if the source is unavailable or fails.
	Fetch() ([]Item, error)
}

// SourceRegistry holds all active sources and aggregates their items.
type SourceRegistry struct {
	sources []Source
}

// NewSourceRegistry creates a new registry with the given sources.
func NewSourceRegistry(sources ...Source) *SourceRegistry {
	return &SourceRegistry{sources: sources}
}

// AddSource adds a source to the registry.
func (r *SourceRegistry) AddSource(s Source) {
	r.sources = append(r.sources, s)
}

// FetchAll fetches items from all sources and aggregates them.
// Each item is tagged with its source name for action lookup.
func (r *SourceRegistry) FetchAll() []Item {
	var all []Item
	for _, s := range r.sources {
		items, err := s.Fetch()
		if err != nil {
			continue
		}
		// Tag each item with its source name
		for i := range items {
			items[i].SourceName = s.Name()
		}
		all = append(all, items...)
	}
	return all
}

// Sources returns the list of registered sources.
func (r *SourceRegistry) Sources() []Source {
	return r.sources
}
