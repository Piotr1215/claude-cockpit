package main

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestDriver wraps the model and provides fluent TUI testing
type TestDriver struct {
	t     *testing.T
	model model
}

// NewTestDriver creates a test driver with initialized model
func NewTestDriver(t *testing.T) *TestDriver {
	m := initialModel()
	m.width = 120
	m.height = 40
	m.ready = true

	// Set up test config with views that show all items (no source filter)
	m.config = &Config{
		Sources: map[string]SourceConfig{
			"test": {
				Actions: []ActionConfig{
					{Key: "enter", Name: "execute"},
				},
			},
		},
		Views: []ViewConfig{
			{Name: "ALL", Key: "1", Source: ""},      // No source filter - shows all
			{Name: "TEST", Key: "2", Source: "test"}, // Filter by test source
		},
	}

	return &TestDriver{t: t, model: m}
}

// WithItems sets up test items
func (d *TestDriver) WithItems(items []cockpitItem) *TestDriver {
	d.model.items = items
	return d
}

// WithResumable sets up resumable tasks
func (d *TestDriver) WithResumable(tasks []resumableTask) *TestDriver {
	d.model.resumable = tasks
	return d
}

// Press simulates a key press
func (d *TestDriver) Press(key string) *TestDriver {
	msg := d.keyMsg(key)
	newModel, _ := d.model.Update(msg)
	d.model = newModel.(model)
	return d
}

// Type simulates typing a string character by character
func (d *TestDriver) Type(s string) *TestDriver {
	for _, ch := range s {
		d.Press(string(ch))
	}
	return d
}

// keyMsg converts a key string to tea.KeyMsg
func (d *TestDriver) keyMsg(key string) tea.KeyMsg {
	switch key {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "ctrl+c":
		return tea.KeyMsg{Type: tea.KeyCtrlC}
	case "ctrl+t":
		return tea.KeyMsg{Type: tea.KeyCtrlT}
	case "ctrl+d":
		return tea.KeyMsg{Type: tea.KeyCtrlD}
	case "ctrl+u":
		return tea.KeyMsg{Type: tea.KeyCtrlU}
	case "up", "arrow_up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down", "arrow_down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "pgup":
		return tea.KeyMsg{Type: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyMsg{Type: tea.KeyPgDown}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	}
}

// ============================================
// Assertions - State
// ============================================

// AssertView checks the current view
func (d *TestDriver) AssertView(expected int) *TestDriver {
	if d.model.view != expected {
		d.t.Errorf("AssertView: got %d, want %d", d.model.view, expected)
	}
	return d
}

// AssertSelected checks the selected index
func (d *TestDriver) AssertSelected(expected int) *TestDriver {
	if d.model.selected != expected {
		d.t.Errorf("AssertSelected: got %d, want %d", d.model.selected, expected)
	}
	return d
}

// AssertFocus checks panel focus
func (d *TestDriver) AssertFocus(expected int) *TestDriver {
	if d.model.focus != expected {
		d.t.Errorf("AssertFocus: got %d, want %d", d.model.focus, expected)
	}
	return d
}

// AssertFilter checks the filter value
func (d *TestDriver) AssertFilter(expected string) *TestDriver {
	if d.model.filter != expected {
		d.t.Errorf("AssertFilter: got %q, want %q", d.model.filter, expected)
	}
	return d
}

// AssertTextarea checks textarea content
func (d *TestDriver) AssertTextarea(expected string) *TestDriver {
	got := d.model.textarea.Value()
	if got != expected {
		d.t.Errorf("AssertTextarea: got %q, want %q", got, expected)
	}
	return d
}

// AssertTextareaContains checks textarea contains substring
func (d *TestDriver) AssertTextareaContains(substr string) *TestDriver {
	got := d.model.textarea.Value()
	if !strings.Contains(got, substr) {
		d.t.Errorf("AssertTextareaContains: %q does not contain %q", got, substr)
	}
	return d
}

// AssertFilterIdx checks filter index for a source
func (d *TestDriver) AssertFilterIdx(source string, expected int) *TestDriver {
	got := d.model.filterIdx[source]
	if got != expected {
		d.t.Errorf("AssertFilterIdx[%s]: got %d, want %d", source, got, expected)
	}
	return d
}

// AssertPreviewOffset checks preview scroll offset
func (d *TestDriver) AssertPreviewOffset(expected int) *TestDriver {
	if d.model.previewOffset != expected {
		d.t.Errorf("AssertPreviewOffset: got %d, want %d", d.model.previewOffset, expected)
	}
	return d
}

// ============================================
// Assertions - Overlays
// ============================================

// AssertHelpVisible checks help overlay visibility
func (d *TestDriver) AssertHelpVisible(expected bool) *TestDriver {
	if d.model.showHelp != expected {
		d.t.Errorf("AssertHelpVisible: got %v, want %v", d.model.showHelp, expected)
	}
	return d
}

// AssertMenuVisible checks menu overlay visibility
func (d *TestDriver) AssertMenuVisible(expected bool) *TestDriver {
	if d.model.showMenu != expected {
		d.t.Errorf("AssertMenuVisible: got %v, want %v", d.model.showMenu, expected)
	}
	return d
}

// AssertMenuIndex checks menu selection index
func (d *TestDriver) AssertMenuIndex(expected int) *TestDriver {
	if d.model.menuIdx != expected {
		d.t.Errorf("AssertMenuIndex: got %d, want %d", d.model.menuIdx, expected)
	}
	return d
}

// ============================================
// Assertions - Items
// ============================================

// AssertItemCount checks number of filtered items
func (d *TestDriver) AssertItemCount(expected int) *TestDriver {
	items := d.model.filteredItems()
	if len(items) != expected {
		d.t.Errorf("AssertItemCount: got %d, want %d", len(items), expected)
	}
	return d
}

// AssertItemCountAtLeast checks minimum filtered items
func (d *TestDriver) AssertItemCountAtLeast(min int) *TestDriver {
	items := d.model.filteredItems()
	if len(items) < min {
		d.t.Errorf("AssertItemCountAtLeast: got %d, want at least %d", len(items), min)
	}
	return d
}

// AssertSelectedItem checks the selected item matches
func (d *TestDriver) AssertSelectedItem(matcher func(cockpitItem) bool, desc string) *TestDriver {
	items := d.model.filteredItems()
	if d.model.selected < 0 || d.model.selected >= len(items) {
		d.t.Errorf("AssertSelectedItem: invalid selection %d (have %d items)", d.model.selected, len(items))
		return d
	}
	item := items[d.model.selected]
	if !matcher(item) {
		d.t.Errorf("AssertSelectedItem: item does not match: %s (got: ID=%q Item=%q)", desc, item.ID, item.Item)
	}
	return d
}

// AssertSelectedItemID checks selected item ID
func (d *TestDriver) AssertSelectedItemID(expected string) *TestDriver {
	return d.AssertSelectedItem(func(i cockpitItem) bool {
		return i.ID == expected
	}, fmt.Sprintf("ID == %q", expected))
}

// AssertSelectedItemSource checks selected item source
func (d *TestDriver) AssertSelectedItemSource(expected string) *TestDriver {
	return d.AssertSelectedItem(func(i cockpitItem) bool {
		return i.SourceName == expected
	}, fmt.Sprintf("Source == %q", expected))
}

// ============================================
// Assertions - Rendered Output
// ============================================

// AssertViewContains checks rendered view contains text
func (d *TestDriver) AssertViewContains(substr string) *TestDriver {
	view := d.model.View()
	if !strings.Contains(view, substr) {
		d.t.Errorf("AssertViewContains: view does not contain %q", substr)
	}
	return d
}

// AssertViewNotContains checks rendered view doesn't contain text
func (d *TestDriver) AssertViewNotContains(substr string) *TestDriver {
	view := d.model.View()
	if strings.Contains(view, substr) {
		d.t.Errorf("AssertViewNotContains: view contains %q but shouldn't", substr)
	}
	return d
}

// ============================================
// Utility
// ============================================

// Tap allows breaking the chain for complex assertions
func (d *TestDriver) Tap(fn func(*TestDriver)) *TestDriver {
	fn(d)
	return d
}

// Model returns the current model for direct access
func (d *TestDriver) Model() model {
	return d.model
}

// FilteredItems returns current filtered items
func (d *TestDriver) FilteredItems() []cockpitItem {
	return d.model.filteredItems()
}
