package main

// Item is the universal data structure for all cockpit items.
// Scripts output JSON: [{"id": "...", "item": "...", "workdir": "..."}]
// Templates can access: {{.ID}}, {{.Item}}, {{.WorkDir}}
type Item struct {
	ID         string `json:"id"`      // unique identifier
	Item       string `json:"item"`    // display text (any string, no newlines)
	WorkDir    string `json:"workdir"` // where to run commands
	SourceName string `json:"-"`       // which source (set by FetchAll, for action lookup)
}

// NewItem creates an Item.
func NewItem(id, item, workDir string) Item {
	return Item{
		ID:      id,
		Item:    item,
		WorkDir: workDir,
	}
}
