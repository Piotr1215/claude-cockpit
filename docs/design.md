# Claude Cockpit Design

A TUI launcher for Claude sessions. Think "fzf with tabs + tmux + Claude".

## Philosophy

1. **Cockpit does zero reasoning** - presents choices, executes commands
2. **Commands are verbatim** - users write exactly what gets executed
3. **One universal Item schema** - fits all data
4. **All sources are scripts** - any language, any data, JSON output

## The Universal Item

Everything is an Item. This schema fits any data:

```json
{
  "id": "unique-id",
  "title": "Display name",
  "type": "task|session|review|custom",
  "workdir": "/path/to/dir",
  "session_id": "for-resumable-sessions",
  "meta": {
    "url": "...",
    "repo": "...",
    "anything": "..."
  }
}
```

Go struct:
```go
type Item struct {
    ID        string
    Title     string
    Type      string
    WorkDir   string
    SessionID string            // if set → resumable
    Meta      map[string]string // extensible
}
```

## Sources = Scripts

Every source is a script that outputs JSON array of Items.

```yaml
# config.yaml
sources:
  linear:
    script: ~/.config/cockpit/sources/linear.sh

  taskwarrior:
    script: ~/.config/cockpit/sources/taskwarrior.py

  prs:
    script: ~/.config/cockpit/sources/prs.sh

  folders:
    script: ~/.config/cockpit/sources/folders.sh
    args:
      path: ~/dev
```

Example script (`linear.sh`):
```bash
#!/bin/bash
curl -s -X POST https://api.linear.app/graphql \
  -H "Authorization: $LINEAR_API_KEY" \
  -d '{"query": "..."}' \
| jq '[.data.viewer.assignedIssues.nodes[] | {
    id: .identifier,
    title: .title,
    type: "incoming",
    meta: {repo: .team.key}
  }]'
```

Example script (`folders.sh`):
```bash
#!/bin/bash
ls -1 "${PATH:-$HOME/dev}" | jq -R -s '
  split("\n") | map(select(length > 0)) | map({
    id: .,
    title: .,
    type: "folder",
    workdir: (env.PATH // (env.HOME + "/dev")) + "/" + .
  })
'
```

## Actions = Commands

Actions are verbatim commands with Go template substitution.

```yaml
sources:
  linear:
    script: ~/.config/cockpit/sources/linear.sh
    actions:
      - key: enter
        name: launch
        command: __claude_with_monitor.sh -- "Work on: {{.Title}}"

      - key: a
        name: autonomous
        command: __claude_with_monitor.sh -- "{{.Title}}" -- "/ops-autonomous-worker"
```

Template variables:
- `{{.ID}}` - item ID
- `{{.Title}}` - item title
- `{{.Type}}` - item type
- `{{.WorkDir}}` - working directory
- `{{.SessionID}}` - for resume
- `{{.GetMeta "key"}}` - metadata value

Shell constructs work:
```yaml
command: setup.sh && claude -- "{{.Title}}"
command: claude -- "/first" && claude -- "/second"
```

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
│   │     actions: [...]                      │  │
│   │   taskwarrior:                          │  │
│   │     script: taskwarrior.py              │  │
│   │     actions: [...]                      │  │
│   └─────────────────────────────────────────┘  │
│                     │                           │
│                     ▼                           │
│   ┌─────────────────────────────────────────┐  │
│   │    Script Execution (any language)      │  │
│   │    → JSON output                        │  │
│   └─────────────────────────────────────────┘  │
│                     │                           │
│                     ▼                           │
│   ┌─────────────────────────────────────────┐  │
│   │          Universal Items                │  │
│   │  [{id, title, type, workdir, meta}]     │  │
│   └─────────────────────────────────────────┘  │
│                     │                           │
│                     ▼                           │
│   ┌─────────────────────────────────────────┐  │
│   │             TUI Display                 │  │
│   │   [RESUME] [INCOMING] [PRS] [CUSTOM]    │  │
│   └─────────────────────────────────────────┘  │
│                     │                           │
│                     ▼ (on action key)           │
│   ┌─────────────────────────────────────────┐  │
│   │         Command Execution               │  │
│   │   Template → Rendered → exec            │  │
│   └─────────────────────────────────────────┘  │
└─────────────────────────────────────────────────┘
```

## Views

Views filter items by type:

```yaml
views:
  - name: RESUME
    key: "1"
    filter: "type:session"

  - name: INCOMING
    key: "2"
    filter: "type:incoming"

  - name: PRS
    key: "3"
    filter: "type:review"
```

## Files

```
├── main.go           # TUI, views, keybindings
├── config.go         # YAML config parsing
├── item.go           # Universal Item struct
├── source.go         # Source interface + registry
├── script_source.go  # Script execution → Items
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

## Implementation Status (2026-01-26)

### Done
- [x] Config loading from YAML (`config.go`)
- [x] Source interface and registry (`source.go`)
- [x] Script source execution (`script_source.go`)
- [x] Template rendering with `RenderPrompt()` (`prompt.go`)
- [x] Universal Item with `SourceName` tagging (`item.go`)
- [x] Dynamic views from config
- [x] Config-driven action lookup (`executeActionForKey`)
- [x] Source scripts: `linear.sh`, `prs.sh`, `sessions.sh`, `folders.sh`

### TODO
- [ ] Remove legacy functions with old static fields (see main.go:677-849)
- [ ] Fix `filteredItems()` - remove `item.Repo` reference
- [ ] Fix `renderList()` - remove `item.LinearID`, `item.Action`, `item.Repo`
- [ ] Fix `renderPreview()` - use `GetMeta()` instead of static fields
- [ ] Delete or refactor: `executeWithMode`, `menuItemCount`, `getMenuItems`, `executeMenuAction`
- [ ] Fix `openInBrowser()` - use `GetMeta("url")`
- [ ] Delete `markTaskDone()` - TaskWarrior specific
- [ ] Build and test end-to-end
