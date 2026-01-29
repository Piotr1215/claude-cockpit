package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScriptSource_Fetch(t *testing.T) {
	// Create a temp script that outputs JSON with new format
	tmpDir := t.TempDir()
	scriptPath := filepath.Join(tmpDir, "source.sh")

	script := `#!/bin/bash
cat <<'EOF'
[
  {"id": "1", "item": "Task One", "workdir": "/home/user/project1"},
  {"id": "2", "item": "Task Two", "workdir": "/home/user/project2"}
]
EOF
`
	os.WriteFile(scriptPath, []byte(script), 0755)

	source := NewScriptSource("test", scriptPath, nil)
	items, err := source.Fetch()
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}

	if len(items) != 2 {
		t.Errorf("Expected 2 items, got %d", len(items))
	}

	// Check first item
	if items[0].ID != "1" {
		t.Errorf("Expected ID '1', got %s", items[0].ID)
	}
	if items[0].Item != "Task One" {
		t.Errorf("Expected item 'Task One', got %s", items[0].Item)
	}
	if items[0].WorkDir != "/home/user/project1" {
		t.Errorf("Expected workdir '/home/user/project1', got %s", items[0].WorkDir)
	}
}

func TestSourceRegistry_FetchAll(t *testing.T) {
	tmpDir := t.TempDir()
	scriptPath := filepath.Join(tmpDir, "source.sh")

	script := `#!/bin/bash
echo '[{"id": "1", "item": "Test Item", "workdir": "/tmp"}]'
`
	os.WriteFile(scriptPath, []byte(script), 0755)

	registry := NewSourceRegistry(
		NewScriptSource("test", scriptPath, nil),
	)

	items := registry.FetchAll()
	if len(items) != 1 {
		t.Errorf("Expected 1 item, got %d", len(items))
	}
	if items[0].SourceName != "test" {
		t.Errorf("Expected SourceName 'test', got %s", items[0].SourceName)
	}
}

func TestNewItem(t *testing.T) {
	item := NewItem("my-id", "my item", "/path/to/dir")

	if item.ID != "my-id" {
		t.Errorf("Expected ID 'my-id', got %s", item.ID)
	}
	if item.Item != "my item" {
		t.Errorf("Expected Item 'my item', got %s", item.Item)
	}
	if item.WorkDir != "/path/to/dir" {
		t.Errorf("Expected WorkDir '/path/to/dir', got %s", item.WorkDir)
	}
}

func TestItemToCockpitItem(t *testing.T) {
	item := NewItem("my-id", "My Display Text", "/home/user/project")
	item.SourceName = "test-source"

	ci := itemToCockpitItem(item)

	if ci.ID != "my-id" {
		t.Errorf("Expected ID my-id, got %s", ci.ID)
	}
	if ci.Item != "My Display Text" {
		t.Errorf("Expected Item 'My Display Text', got %s", ci.Item)
	}
	if ci.WorkDir != "/home/user/project" {
		t.Errorf("Expected WorkDir '/home/user/project', got %s", ci.WorkDir)
	}
	if ci.SourceName != "test-source" {
		t.Errorf("Expected SourceName 'test-source', got %s", ci.SourceName)
	}
}

func TestGetMeta(t *testing.T) {
	item := Item{
		ID:   "test",
		Meta: map[string]string{"url": "https://example.com", "team": "DOC"},
	}

	if got := item.GetMeta("url"); got != "https://example.com" {
		t.Errorf("GetMeta(url) = %q, want %q", got, "https://example.com")
	}
	if got := item.GetMeta("team"); got != "DOC" {
		t.Errorf("GetMeta(team) = %q, want %q", got, "DOC")
	}
	if got := item.GetMeta("missing"); got != "" {
		t.Errorf("GetMeta(missing) = %q, want empty", got)
	}
}

func TestGetMeta_NilMap(t *testing.T) {
	item := Item{ID: "test"}
	if got := item.GetMeta("any"); got != "" {
		t.Errorf("GetMeta on nil Meta = %q, want empty", got)
	}
}

func TestScriptSource_FetchWithMeta(t *testing.T) {
	tmpDir := t.TempDir()
	scriptPath := filepath.Join(tmpDir, "source.sh")

	script := `#!/bin/bash
cat <<'EOF'
[{"id": "1", "item": "Test", "workdir": "/tmp", "meta": {"url": "https://test.com", "team": "DOC"}}]
EOF
`
	os.WriteFile(scriptPath, []byte(script), 0755)

	source := NewScriptSource("test", scriptPath, nil)
	items, err := source.Fetch()
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}

	if len(items) != 1 {
		t.Fatalf("Expected 1 item, got %d", len(items))
	}
	if items[0].GetMeta("url") != "https://test.com" {
		t.Errorf("Meta url = %q, want %q", items[0].GetMeta("url"), "https://test.com")
	}
	if items[0].GetMeta("team") != "DOC" {
		t.Errorf("Meta team = %q, want %q", items[0].GetMeta("team"), "DOC")
	}
}

func TestScriptSource_ScriptOverride(t *testing.T) {
	tmpDir := t.TempDir()

	// Default script
	defaultScript := filepath.Join(tmpDir, "default.sh")
	os.WriteFile(defaultScript, []byte(`#!/bin/bash
echo '[{"id": "default", "item": "Default Item", "workdir": "/tmp"}]'
`), 0755)

	// Override script
	overrideScript := filepath.Join(tmpDir, "override.sh")
	os.WriteFile(overrideScript, []byte(`#!/bin/bash
echo '[{"id": "override", "item": "Override Item", "workdir": "/tmp"}]'
`), 0755)

	source := NewScriptSource("test", defaultScript, nil)

	// Fetch with default script
	items, err := source.Fetch()
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if items[0].ID != "default" {
		t.Errorf("Expected ID 'default', got %s", items[0].ID)
	}

	// Set override and fetch again
	source.SetScriptOverride(overrideScript)
	items, err = source.Fetch()
	if err != nil {
		t.Fatalf("Fetch with override failed: %v", err)
	}
	if items[0].ID != "override" {
		t.Errorf("Expected ID 'override', got %s", items[0].ID)
	}

	// Clear override and verify default is used again
	source.SetScriptOverride("")
	items, err = source.Fetch()
	if err != nil {
		t.Fatalf("Fetch after clear failed: %v", err)
	}
	if items[0].ID != "default" {
		t.Errorf("Expected ID 'default' after clear, got %s", items[0].ID)
	}
}
