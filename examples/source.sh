#!/usr/bin/env bash
# Example source script for Claude Cockpit
# Output: JSON array of items

set -eo pipefail

# FILTER env var contains the current filter (from ctrl+t cycling)
filter="${FILTER:-all}"

# Your logic here - query APIs, read files, etc.
# Must output JSON array with this schema:
#
# Required fields:
#   id      - Unique identifier (used in session names, templates)
#   item    - Display text shown in the list
#   workdir - Working directory for commands (can be empty)
#
# Optional fields:
#   meta    - Object with arbitrary key/value pairs (access via {{.GetMeta "key"}})

# Example: list git repos
find ~/dev -maxdepth 2 -name ".git" -type d 2>/dev/null | while read -r gitdir; do
  dir=$(dirname "$gitdir")
  name=$(basename "$dir")
  echo "$name|$dir"
done | jq -R -s 'split("\n") | map(select(length > 0)) | map(split("|")) | map({
  id: .[0],
  item: .[0],
  workdir: .[1]
})'

# Example with metadata:
# jq -n '[{
#   "id": "proj-123",
#   "item": "My Project",
#   "workdir": "/home/user/projects/myproject",
#   "meta": {
#     "url": "https://github.com/user/myproject",
#     "priority": "high"
#   }
# }]'
