package main

import (
	"github.com/GianlucaP106/gotmux/gotmux"
)

// GetActiveSessions returns a map of all tmux session names that are currently running
func GetActiveSessions() map[string]bool {
	active := make(map[string]bool)

	tmux, err := gotmux.DefaultTmux()
	if err != nil {
		return active
	}

	sessions, err := tmux.ListSessions()
	if err != nil {
		return active
	}

	for _, s := range sessions {
		active[s.Name] = true
	}

	return active
}

// HasSession checks if a session with the given name exists
func HasSession(name string) bool {
	tmux, err := gotmux.DefaultTmux()
	if err != nil {
		return false
	}

	sessions, err := tmux.ListSessions()
	if err != nil {
		return false
	}

	for _, s := range sessions {
		if s.Name == name {
			return true
		}
	}
	return false
}
