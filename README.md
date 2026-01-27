# Claude Cockpit

TUI launcher for Claude sessions. Think "fzf with tabs + tmux + Claude".

## Install

```bash
go install github.com/Piotr1215/claude-cockpit@latest
```

Or build from source:
```bash
git clone https://github.com/Piotr1215/claude-cockpit
cd claude-cockpit
go build -o cockpit .
```

## Usage

```bash
cockpit
```

## Configuration

Config lives at `~/.config/claude-cockpit/config.yaml`.

### Sources

Sources are scripts that output JSON arrays:

```yaml
sources:
  tasks:
    script: ~/.config/claude-cockpit/sources/tasks.sh
    session_pattern: "claude-{{.ID}}"
    actions:
      - key: enter
        name: launch
        command: 'tmux new-session -d -s "claude-{{.ID}}" -c "{{.WorkDir}}" "claude"'
```

Scripts output items:
```json
[{"id": "123", "item": "Fix bug", "workdir": "/home/user/project"}]
```

### Views

Views filter items by source:

```yaml
views:
  - name: TASKS
    key: "1"
    source: tasks
```

### Template Variables

- `{{.ID}}` - item ID
- `{{.Item}}` - display text
- `{{.WorkDir}}` - working directory
- `{{.SessionID}}` - resolved session name (for resume)

## Keybindings

| Key | Action |
|-----|--------|
| j/k | Navigate |
| g/G | Top/bottom |
| 1-9 | Jump to view |
| Tab | Switch focus |
| Enter | Execute action |
| x | Action menu |
| / | Filter |
| ctrl+t | Cycle source filters |
| r | Refresh |
| ? | Help |
| q | Quit |

## Philosophy

1. Cockpit does zero reasoning - presents choices, executes commands
2. Commands are verbatim - users write exactly what gets executed
3. One universal Item schema - fits all data
4. All sources are scripts - any language, any data, JSON output

See [examples/](examples/) for full config and source script examples.
See [docs/design.md](docs/design.md) for architecture details.
