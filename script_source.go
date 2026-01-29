package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ScriptSource runs an external script that outputs JSON items.
type ScriptSource struct {
	name           string
	script         string
	scriptOverride string // per-filter script override
	args           map[string]string
	filter         string // current filter (passed as FILTER env var)
}

// NewScriptSource creates a new script source.
func NewScriptSource(name, script string, args map[string]string) *ScriptSource {
	// Expand ~ in script path
	if len(script) > 0 && script[0] == '~' {
		home, _ := os.UserHomeDir()
		script = filepath.Join(home, script[1:])
	}
	return &ScriptSource{
		name:   name,
		script: script,
		args:   args,
	}
}

// Name returns the source name.
func (s *ScriptSource) Name() string {
	return s.name
}

// SetFilter sets the current filter (passed as FILTER env var to script).
func (s *ScriptSource) SetFilter(filter string) {
	s.filter = filter
}

// SetScriptOverride sets a per-filter script override.
// When set, Fetch() uses this script instead of the default.
func (s *ScriptSource) SetScriptOverride(script string) {
	if script == "" {
		s.scriptOverride = ""
		return
	}
	// Expand ~ in script path
	if len(script) > 0 && script[0] == '~' {
		home, _ := os.UserHomeDir()
		script = filepath.Join(home, script[1:])
	}
	s.scriptOverride = script
}

// Fetch runs the script and parses the JSON output.
// Scripts output: [{"id": "...", "item": "...", "workdir": "..."}]
func (s *ScriptSource) Fetch() ([]Item, error) {
	// Use override script if set, otherwise default
	scriptPath := s.script
	if s.scriptOverride != "" {
		scriptPath = s.scriptOverride
	}

	// Build command with args as environment variables
	cmd := exec.Command(scriptPath)
	cmd.Env = os.Environ()
	for k, v := range s.args {
		cmd.Env = append(cmd.Env, strings.ToUpper(k)+"="+v)
	}
	// Pass current filter
	if s.filter != "" {
		cmd.Env = append(cmd.Env, "FILTER="+s.filter)
	}

	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}

	var items []Item
	if err := json.Unmarshal(out, &items); err != nil {
		return nil, err
	}

	return items, nil
}
