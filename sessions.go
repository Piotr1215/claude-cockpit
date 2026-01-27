package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ClaudeSession represents a resumable Claude session from sessions-index.json
type ClaudeSession struct {
	SessionID    string    `json:"sessionId"`
	Summary      string    `json:"summary"`
	MessageCount int       `json:"messageCount"`
	Created      time.Time `json:"created"`
	Modified     time.Time `json:"modified"`
	GitBranch    string    `json:"gitBranch"`
	ProjectPath  string    `json:"projectPath"`
}

// sessionsIndex matches the structure of sessions-index.json
type sessionsIndex struct {
	Version      int             `json:"version"`
	Entries      []ClaudeSession `json:"entries"`
	OriginalPath string          `json:"originalPath"`
}

// GetSessionsForPath returns Claude sessions for a given working directory.
// Sessions are sorted by modified time (most recent first).
func GetSessionsForPath(workdir string) []ClaudeSession {
	if workdir == "" {
		return nil
	}

	// Expand ~ if present
	if strings.HasPrefix(workdir, "~") {
		home, _ := os.UserHomeDir()
		workdir = filepath.Join(home, workdir[1:])
	}

	// Clean the path
	workdir = filepath.Clean(workdir)

	// Convert path to Claude's project folder format
	// /home/decoder/dev/foo -> -home-decoder-dev-foo
	projectFolder := strings.ReplaceAll(workdir, "/", "-")
	if strings.HasPrefix(projectFolder, "-") {
		// Keep the leading dash (from absolute path)
	}

	home, _ := os.UserHomeDir()
	indexPath := filepath.Join(home, ".claude", "projects", projectFolder, "sessions-index.json")

	data, err := os.ReadFile(indexPath)
	if err != nil {
		return nil
	}

	var index sessionsIndex
	if err := json.Unmarshal(data, &index); err != nil {
		return nil
	}

	// Sort by modified time (most recent first)
	sessions := index.Entries
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].Modified.After(sessions[j].Modified)
	})

	return sessions
}

// FormatSessionAge returns a human-readable age string
func FormatSessionAge(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return t.Format("15:04")
	case d < 24*time.Hour:
		return t.Format("15:04")
	default:
		return t.Format("Jan 2")
	}
}
