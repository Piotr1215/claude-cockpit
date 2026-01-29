package main

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func TestFilterConfig_UnmarshalYAML_String(t *testing.T) {
	yamlStr := `
filters:
  - open
  - closed
`
	var cfg struct {
		Filters []FilterConfig `yaml:"filters"`
	}
	if err := yaml.Unmarshal([]byte(yamlStr), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if len(cfg.Filters) != 2 {
		t.Fatalf("Expected 2 filters, got %d", len(cfg.Filters))
	}
	if cfg.Filters[0].Name != "open" {
		t.Errorf("Expected filter name 'open', got %s", cfg.Filters[0].Name)
	}
	if cfg.Filters[1].Name != "closed" {
		t.Errorf("Expected filter name 'closed', got %s", cfg.Filters[1].Name)
	}
	// String filters should have empty script and actions
	if cfg.Filters[0].Script != "" {
		t.Errorf("Expected empty script for string filter, got %s", cfg.Filters[0].Script)
	}
	if len(cfg.Filters[0].Actions) != 0 {
		t.Errorf("Expected empty actions for string filter, got %d", len(cfg.Filters[0].Actions))
	}
}

func TestFilterConfig_UnmarshalYAML_Object(t *testing.T) {
	yamlStr := `
filters:
  - name: pending
    script: /path/to/pending.sh
    actions:
      - key: enter
        name: start
        command: task start {{.ID}}
  - name: active
    script: /path/to/active.sh
`
	var cfg struct {
		Filters []FilterConfig `yaml:"filters"`
	}
	if err := yaml.Unmarshal([]byte(yamlStr), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if len(cfg.Filters) != 2 {
		t.Fatalf("Expected 2 filters, got %d", len(cfg.Filters))
	}

	// First filter with script and actions
	if cfg.Filters[0].Name != "pending" {
		t.Errorf("Expected filter name 'pending', got %s", cfg.Filters[0].Name)
	}
	if cfg.Filters[0].Script != "/path/to/pending.sh" {
		t.Errorf("Expected script '/path/to/pending.sh', got %s", cfg.Filters[0].Script)
	}
	if len(cfg.Filters[0].Actions) != 1 {
		t.Fatalf("Expected 1 action, got %d", len(cfg.Filters[0].Actions))
	}
	if cfg.Filters[0].Actions[0].Key != "enter" {
		t.Errorf("Expected action key 'enter', got %s", cfg.Filters[0].Actions[0].Key)
	}

	// Second filter with only script
	if cfg.Filters[1].Name != "active" {
		t.Errorf("Expected filter name 'active', got %s", cfg.Filters[1].Name)
	}
	if cfg.Filters[1].Script != "/path/to/active.sh" {
		t.Errorf("Expected script '/path/to/active.sh', got %s", cfg.Filters[1].Script)
	}
	if len(cfg.Filters[1].Actions) != 0 {
		t.Errorf("Expected no actions, got %d", len(cfg.Filters[1].Actions))
	}
}

func TestFilterConfig_UnmarshalYAML_Mixed(t *testing.T) {
	yamlStr := `
filters:
  - open
  - name: pending
    script: /path/to/pending.sh
  - closed
`
	var cfg struct {
		Filters []FilterConfig `yaml:"filters"`
	}
	if err := yaml.Unmarshal([]byte(yamlStr), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if len(cfg.Filters) != 3 {
		t.Fatalf("Expected 3 filters, got %d", len(cfg.Filters))
	}
	if cfg.Filters[0].Name != "open" {
		t.Errorf("Expected 'open', got %s", cfg.Filters[0].Name)
	}
	if cfg.Filters[1].Name != "pending" {
		t.Errorf("Expected 'pending', got %s", cfg.Filters[1].Name)
	}
	if cfg.Filters[1].Script != "/path/to/pending.sh" {
		t.Errorf("Expected script path, got %s", cfg.Filters[1].Script)
	}
	if cfg.Filters[2].Name != "closed" {
		t.Errorf("Expected 'closed', got %s", cfg.Filters[2].Name)
	}
}

func TestSourceConfig_GetEffectiveScript(t *testing.T) {
	sc := SourceConfig{
		Script: "/default/script.sh",
		Filters: []FilterConfig{
			{Name: "all"},                            // no override
			{Name: "pending", Script: "/pending.sh"}, // has override
			{Name: "active", Script: "/active.sh"},   // has override
		},
	}

	// Index -1 should return default
	if got := sc.GetEffectiveScript(-1); got != "/default/script.sh" {
		t.Errorf("GetEffectiveScript(-1) = %s, want /default/script.sh", got)
	}

	// Filter without script override returns default
	if got := sc.GetEffectiveScript(0); got != "/default/script.sh" {
		t.Errorf("GetEffectiveScript(0) = %s, want /default/script.sh", got)
	}

	// Filter with script override returns override
	if got := sc.GetEffectiveScript(1); got != "/pending.sh" {
		t.Errorf("GetEffectiveScript(1) = %s, want /pending.sh", got)
	}

	// Another filter with override
	if got := sc.GetEffectiveScript(2); got != "/active.sh" {
		t.Errorf("GetEffectiveScript(2) = %s, want /active.sh", got)
	}

	// Out of bounds returns default
	if got := sc.GetEffectiveScript(99); got != "/default/script.sh" {
		t.Errorf("GetEffectiveScript(99) = %s, want /default/script.sh", got)
	}
}

func TestSourceConfig_GetEffectiveActions(t *testing.T) {
	defaultActions := []ActionConfig{
		{Key: "enter", Name: "default-action"},
	}
	pendingActions := []ActionConfig{
		{Key: "enter", Name: "start"},
		{Key: "d", Name: "done"},
	}

	sc := SourceConfig{
		Actions: defaultActions,
		Filters: []FilterConfig{
			{Name: "all"}, // no override
			{Name: "pending", Actions: pendingActions}, // has override
		},
	}

	// Filter without actions override returns default
	actions := sc.GetEffectiveActions(0)
	if len(actions) != 1 || actions[0].Name != "default-action" {
		t.Errorf("GetEffectiveActions(0) should return default actions")
	}

	// Filter with actions override returns override
	actions = sc.GetEffectiveActions(1)
	if len(actions) != 2 || actions[0].Name != "start" {
		t.Errorf("GetEffectiveActions(1) should return pending actions")
	}

	// Out of bounds returns default
	actions = sc.GetEffectiveActions(99)
	if len(actions) != 1 || actions[0].Name != "default-action" {
		t.Errorf("GetEffectiveActions(99) should return default actions")
	}
}

func TestSourceConfig_GetFilterName(t *testing.T) {
	sc := SourceConfig{
		Filters: []FilterConfig{
			{Name: "open"},
			{Name: "closed"},
		},
	}

	if got := sc.GetFilterName(0); got != "open" {
		t.Errorf("GetFilterName(0) = %s, want 'open'", got)
	}
	if got := sc.GetFilterName(1); got != "closed" {
		t.Errorf("GetFilterName(1) = %s, want 'closed'", got)
	}
	if got := sc.GetFilterName(-1); got != "" {
		t.Errorf("GetFilterName(-1) = %s, want empty", got)
	}
	if got := sc.GetFilterName(99); got != "" {
		t.Errorf("GetFilterName(99) = %s, want empty", got)
	}
}
