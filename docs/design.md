# Claude Cockpit Design

A TUI launcher for Claude sessions. Think "fzf with tabs + tmux + Claude".

## Philosophy

1. **Cockpit does zero reasoning** - presents choices, executes commands
2. **Commands are verbatim** - users write exactly what gets executed
3. **One universal Item schema** - fits all data
4. **All sources are scripts** - any language, any data, JSON output

## The Universal Item

Everything is an Item. This minimal schema fits any data:

```json
{
  "id": "unique-id",
  "item": "Display text",
  "workdir": "/path/to/dir"
}
```

Go struct:
```go
type Item struct {
    ID         string `json:"id"`
    Item       string `json:"item"`
    WorkDir    string `json:"workdir"`
    SourceName string `json:"-"` // set by registry
}
```

## Sources = Scripts

Every source is a script that outputs JSON array of Items.

```yaml
# ~/.config/claude-cockpit/config.yaml
sources:
  linear:
    script: ~/.config/claude-cockpit/sources/linear.sh
    actions:
      - key: enter
        name: autonomous
        command: 'tmux new-session -d -s "claude-{{.ID}}" ...'

  tasks:
    script: ~/.config/claude-cockpit/sources/sessions.sh
    filters:
      - current
      - workdone

  folders:
    script: ~/.config/claude-cockpit/sources/folders.sh
```

Example script (`linear.sh`):
```bash
#!/bin/bash
curl -s -X POST https://api.linear.app/graphql \
  -H "Authorization: $LINEAR_API_KEY" \
  -d '{"query": "..."}' \
| jq '[.data.viewer.assignedIssues.nodes[] | {
    id: .identifier,
    item: .title,
    workdir: ""
  }]'
```

Example script (`folders.sh`):
```bash
#!/bin/bash
ls -1d ~/dev/*/ | jq -R -s 'split("\n") | map(select(length > 0)) | map({
  id: (. | split("/") | .[-2]),
  item: .,
  workdir: (. | rtrimstr("/"))
})'
```

## Actions = Commands

Actions are verbatim commands with Go template substitution.

```yaml
sources:
  linear:
    script: ~/.config/claude-cockpit/sources/linear.sh
    actions:
      - key: enter
        name: autonomous
        command: 'tmux new-session -d -s "claude-{{.ID}}" -c "{{.WorkDir}}" "__claude_with_monitor.sh -- \"{{.Item}}\" -- \"/ops-autonomous-worker\""'
```

Template variables:
- `{{.ID}}` - item ID
- `{{.Item}}` - item display text
- `{{.WorkDir}}` - working directory

## Architecture

```
┌─────────────────────────────────────────────────┐
│                   COCKPIT                       │
│                                                 │
│   Config (YAML)                                 │
│   ┌─────────────────────────────────────────┐  │
│   │ sources:                                │  │
│   │   linear:                               │  │
│   │     script: linear.sh                   │  │
│   │     filters: [current, backlog]         │  │
│   │     actions: [...]                      │  │
│   └─────────────────────────────────────────┘  │
│                     │                           │
│                     ▼                           │
│   ┌─────────────────────────────────────────┐  │
│   │    Script Execution (any language)      │  │
│   │    FILTER env var passed to script      │  │
│   │    → JSON output                        │  │
│   └─────────────────────────────────────────┘  │
│                     │                           │
│                     ▼                           │
│   ┌─────────────────────────────────────────┐  │
│   │          Universal Items                │  │
│   │  [{id, item, workdir}]                  │  │
│   │  Tagged with SourceName                 │  │
│   └─────────────────────────────────────────┘  │
│                     │                           │
│                     ▼                           │
│   ┌─────────────────────────────────────────┐  │
│   │             TUI Display                 │  │
│   │   [TASKS] [LINEAR] [PRS] [FOLDERS]      │  │
│   │   Loading spinner, filter, scroll       │  │
│   └─────────────────────────────────────────┘  │
│                     │                           │
│                     ▼ (on action key)           │
│   ┌─────────────────────────────────────────┐  │
│   │         Command Execution               │  │
│   │   Template → Rendered → bash -c         │  │
│   │   (tmux sessions run in background)     │  │
│   └─────────────────────────────────────────┘  │
└─────────────────────────────────────────────────┘
```

## Views

Views filter items by source name:

```yaml
views:
  - name: TASKS
    key: "1"
    source: tasks

  - name: LINEAR
    key: "2"
    source: linear

  - name: PRS
    key: "3"
    source: prs
```

## Keybindings

| Key | Action |
|-----|--------|
| j/k | Navigate up/down |
| g/G | Go to top/bottom |
| h/l | Previous/next view |
| 1-9 | Jump to view |
| Tab | Switch panel focus |
| Enter | Execute default action |
| x/Space | Open action menu |
| / | Start filter |
| Esc | Clear filter / quit |
| r | Refresh data |
| e | Edit config |
| ctrl+t | Cycle source filters |
| ? | Help overlay |
| q | Quit |

## Files

```
├── main.go           # TUI, views, keybindings
├── config.go         # YAML config parsing
├── item.go           # Universal Item struct
├── source.go         # Source interface + registry
├── script_source.go  # Script execution → Items
├── tmux.go           # tmux session tracking
├── sessions.go       # Session discovery for resume
├── main_test.go      # lazygit-style UI tests
├── test_driver.go    # Test infrastructure
└── docs/
    └── design.md     # This file
```

## Key Insight

The power is in the simplicity:
- **One data structure** (Item) that fits everything
- **One source type** (script) that can produce anything
- **One action type** (command) that can do anything

Users write scripts in any language. Cockpit just displays and executes.

---

## Implementation Status (2026-01-27)

### Done ✓
- [x] Config loading from YAML
- [x] Source interface and registry
- [x] Script source execution with FILTER env var
- [x] Template rendering for actions
- [x] Universal Item with SourceName tagging
- [x] Dynamic views from config
- [x] Config-driven action lookup
- [x] Source scripts: linear.sh, prs.sh, sessions.sh, folders.sh
- [x] Loading spinner animation
- [x] Filter cycling (ctrl+t)
- [x] tmux session spawning
- [x] Manual refresh

### TODO
- [ ] Resume session selector (hierarchical view)
- [x] Show/switch to active sessions (tmux integration)
- [ ] Edit source scripts from UI
- [ ] Interactive action builder
- [x] README
