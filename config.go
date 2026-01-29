package main

import (
	"os"
	"path/filepath"
	"text/template"

	"gopkg.in/yaml.v3"
)

// Config holds the cockpit configuration.
type Config struct {
	Sources       map[string]SourceConfig `yaml:"sources"`
	Prompts       map[string]PromptConfig `yaml:"prompts"`
	Views         []ViewConfig            `yaml:"views"`
	Resume        string                  `yaml:"resume"`         // global resume command template
	SessionPrefix string                  `yaml:"session_prefix"` // tmux session name prefix for tracking
}

// PromptConfig defines a prompt template for actions.
type PromptConfig struct {
	Key      string `yaml:"key"`      // keyboard shortcut
	Template string `yaml:"template"` // Go template string
}

// FilterConfig defines a filter that can have its own script and actions.
// Supports both string format (backward compatible) and object format.
type FilterConfig struct {
	Name    string         `yaml:"name"`
	Script  string         `yaml:"script"`  // optional: override source script
	Actions []ActionConfig `yaml:"actions"` // optional: override source actions
}

// UnmarshalYAML handles both string and object filter formats.
func (f *FilterConfig) UnmarshalYAML(value *yaml.Node) error {
	// Try string first (backward compatible)
	if value.Kind == yaml.ScalarNode {
		f.Name = value.Value
		return nil
	}

	// Object format
	type rawFilter FilterConfig
	return value.Decode((*rawFilter)(f))
}

// SourceConfig defines a data source.
type SourceConfig struct {
	Type           string            `yaml:"type"`            // builtin types: linear, taskwarrior, prs, sessions, folder, script
	Path           string            `yaml:"path"`            // for folder source
	Script         string            `yaml:"script"`          // for script source
	Refresh        int               `yaml:"refresh"`         // refresh interval in seconds (0 = manual)
	Filters        []FilterConfig    `yaml:"filters"`         // available filters for ctrl+t
	Actions        []ActionConfig    `yaml:"actions"`         // actions for this source
	Args           map[string]string `yaml:"args"`            // extra args for scripts
	SessionPattern string            `yaml:"session_pattern"` // tmux session name pattern (e.g., "claude-{{.ID}}")
}

// ActionConfig defines an action that can be performed on an item.
type ActionConfig struct {
	Key     string `yaml:"key"`     // keyboard shortcut (enter, a, r, etc.)
	Name    string `yaml:"name"`    // display name
	Command string `yaml:"command"` // full command to execute (Go template)
	// Template variables: {{.ID}}, {{.Title}}, {{.Type}}, {{.WorkDir}}, {{.GetMeta "key"}}
	// Examples:
	//   claude "Work on: {{.Title}}"
	//   claude "{{.Title}}" -- "/ops-autonomous-worker"
	//   __claude_with_monitor.sh -- "{{.Title}}"
	//   any-script.sh "{{.ID}}" "{{.WorkDir}}"
}

// ViewConfig defines a filtered view (tab).
type ViewConfig struct {
	Name   string `yaml:"name"`   // display name
	Key    string `yaml:"key"`    // keyboard shortcut (1, 2, 3, etc.)
	Source string `yaml:"source"` // source name this view shows
	Filter string `yaml:"filter"` // default filter (optional)
}

// DefaultConfig returns the default configuration.
// Built-in sources (Linear, TaskWarrior sessions, PRs) are handled by main.go.
// This config allows adding additional sources via scripts/folders.
func DefaultConfig() *Config {
	return &Config{
		Sources: map[string]SourceConfig{
			// Empty by default - built-in sources are fetched directly
			// Users can add custom sources here:
			// "dev": {Type: "folder", Path: "~/dev"},
			// "custom": {Type: "script", Script: "~/.config/cockpit/my-source.sh"},
		},
		Views: []ViewConfig{
			// Views are hardcoded in main.go for now
			// Future: make views configurable
		},
	}
}

// LoadConfig loads configuration from the given path.
// If the file doesn't exist, returns the default config.
func LoadConfig(path string) (*Config, error) {
	// Expand ~ to home directory
	if len(path) > 0 && path[0] == '~' {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, path[1:])
	}

	cfg := DefaultConfig()

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil // Return default config if file doesn't exist
		}
		return nil, err
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}

// ConfigPath returns the default config file path.
func ConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "claude-cockpit", "config.yaml")
}

// RenderPrompt renders a prompt template with the given item.
func RenderPrompt(tmplStr string, item Item) (string, error) {
	tmpl, err := template.New("prompt").Parse(tmplStr)
	if err != nil {
		return "", err
	}

	var buf []byte
	w := &byteWriter{buf: &buf}
	if err := tmpl.Execute(w, item); err != nil {
		return "", err
	}

	return string(buf), nil
}

// byteWriter is a simple io.Writer that writes to a byte slice.
type byteWriter struct {
	buf *[]byte
}

func (w *byteWriter) Write(p []byte) (n int, err error) {
	*w.buf = append(*w.buf, p...)
	return len(p), nil
}

// GetViewByKey returns the view config for the given key.
func (c *Config) GetViewByKey(key string) *ViewConfig {
	for i := range c.Views {
		if c.Views[i].Key == key {
			return &c.Views[i]
		}
	}
	return nil
}

// GetSourceByName returns the source config for the given name.
func (c *Config) GetSourceByName(name string) *SourceConfig {
	if sc, ok := c.Sources[name]; ok {
		return &sc
	}
	return nil
}

// GetFilterName returns the filter name at the given index.
func (sc *SourceConfig) GetFilterName(idx int) string {
	if idx < 0 || idx >= len(sc.Filters) {
		return ""
	}
	return sc.Filters[idx].Name
}

// GetEffectiveScript returns the script for the given filter index.
// Returns the filter's script if set, otherwise the source's script.
func (sc *SourceConfig) GetEffectiveScript(filterIdx int) string {
	if filterIdx >= 0 && filterIdx < len(sc.Filters) {
		if sc.Filters[filterIdx].Script != "" {
			return sc.Filters[filterIdx].Script
		}
	}
	return sc.Script
}

// GetEffectiveActions returns the actions for the given filter index.
// Returns the filter's actions if set, otherwise the source's actions.
func (sc *SourceConfig) GetEffectiveActions(filterIdx int) []ActionConfig {
	if filterIdx >= 0 && filterIdx < len(sc.Filters) {
		if len(sc.Filters[filterIdx].Actions) > 0 {
			return sc.Filters[filterIdx].Actions
		}
	}
	return sc.Actions
}

// BuildSources creates Source instances from the config.
// All sources are scripts that output JSON - maximum extensibility.
func (c *Config) BuildSources() []Source {
	var sources []Source
	if c.Sources == nil {
		return sources
	}
	for name, sc := range c.Sources {
		// Every source is a script - no dedicated Go types
		if sc.Script != "" {
			sources = append(sources, NewScriptSource(name, sc.Script, sc.Args))
		}
	}
	return sources
}
