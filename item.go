package main

// Item is the universal data structure for all cockpit items.
// Scripts output JSON: [{"id": "...", "item": "...", "workdir": "...", "meta": {...}}]
// Templates: {{.ID}}, {{.Item}}, {{.WorkDir}}, {{.GetMeta "key"}}
type Item struct {
	ID         string            `json:"id"`
	Item       string            `json:"item"`
	WorkDir    string            `json:"workdir"`
	Meta       map[string]string `json:"meta,omitempty"`
	SourceName string            `json:"-"`
}

// GetMeta returns a meta value or empty string.
func (i Item) GetMeta(key string) string {
	if i.Meta == nil {
		return ""
	}
	return i.Meta[key]
}

// NewItem creates an Item.
func NewItem(id, item, workDir string) Item {
	return Item{ID: id, Item: item, WorkDir: workDir}
}
