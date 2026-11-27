#!/usr/bin/env bash
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd)"
project="${COMPOSE_PROJECT_NAME:-}"
if [[ "${1:-}" == --project ]]; then
  project="${2:?--project requires a name}"
  shift 2
fi
if [[ -z "$project" ]]; then
  projects=$(docker ps --filter label=com.docker.compose.service=server \
    --filter "label=com.docker.compose.project.config_files=$root/deploy/dev/compose.yml" \
    --format '{{.Label "com.docker.compose.project"}}' | sort -u)
  [[ -n "$projects" ]] || { echo 'Start the local compose server first, or specify --project NAME.' >&2; exit 1; }
  [[ "$projects" != *$'\n'* ]] || { echo 'Multiple local projects are running; specify --project NAME.' >&2; exit 1; }
  project="$projects"
fi
container=$(docker compose -p "$project" -f "$root/deploy/dev/compose.yml" ps -q server)
[[ -n "$container" ]] || { echo 'Start the local compose server first.' >&2; exit 1; }
volume=$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/app/data"}}{{if eq .Type "volume"}}{{.Name}}{{end}}{{end}}{{end}}' "$container")
[[ -n "$volume" ]] || { echo 'Expected a named local lab data volume.' >&2; exit 1; }
# Bootstrap writes the read-only readiness marker as root:root (0640).
exec docker run --rm -i --network none --user 10001:10001 --group-add 0 \
  -v "$volume:/data" -v "$root/deploy/dev/seed-telemetry.py:/seed.py:ro" \
  python:3.12-alpine@sha256:c5ba3deef00c7758561a0f03c26f44f10589263d40e732b8748e0d1f38f6dd89 python -u /seed.py "$@"
