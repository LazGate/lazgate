#!/usr/bin/env bash
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd)"
project="${LAZ_DEV_PROJECT:-lazgate-dev}"
if [[ ${1:-} == --project ]]; then project="${2:?project name required}"; shift 2; fi
[[ "$project" =~ ^[a-z0-9][a-z0-9_-]*$ ]] || { echo 'Invalid project name' >&2; exit 2; }
command="${1:-up}"
if [[ $# -gt 0 ]]; then shift; fi
compose=(docker compose -p "$project" -f "$root/deploy/dev/compose.yml")
help() {
  printf '%s\n' 'Usage: bash deploy/dev/dev.sh [--project NAME] COMMAND [ARGS]' \
    '  up           Build and start server + Hysteria + Amnezia + MASQUE' \
    '  demo [ARGS]  Start the lab and seed dashboard data (add --watch to keep it online)' \
    '  seed [ARGS]  Seed an existing lab; --clear removes only demo fixtures' \
    '  targets      Start two empty SSH targets for installation experiments' \
    '  status       Container health and endpoints' \
    '  credentials  Display local owner invitation and node SSH passwords' \
    '  logs [NAME]  Follow logs (server by default)' \
    '  stop         Stop this project, preserving data' \
    '  reset --yes  Delete only this project and its volumes' \
    '  bench [ARGS] Build and run an isolated workload; --help for scenarios' \
    '  test-awg     Exercise a real local Amnezia tunnel using the built lab image' \
    '  test-masque  Run SSH installation/edit/rollback against a test CA (requires Go)' \
    '  doctor       Check Docker and Compose prerequisites'
}
case "$command" in help|--help|-h) help; exit 0;; esac
command -v docker >/dev/null || { echo 'Install and start Docker Desktop on macOS, or Docker Engine with Compose v2 on Ubuntu.' >&2; exit 1; }
docker info >/dev/null
docker compose version >/dev/null
version=$(docker compose version --short)
version=${version#v}
IFS=. read -r major minor patch <<< "$version"
if (( major < 2 || (major == 2 && minor < 24) || (major == 2 && minor == 24 && ${patch%%[^0-9]*} < 4) )); then
  echo 'Docker Compose 2.24.4 or newer is required.' >&2; exit 1
fi
case "$command" in
  doctor) docker version --format '{{.Server.Os}}/{{.Server.Arch}}'; docker compose version;;
  up|demo)
    "${compose[@]}" up -d --build --wait --wait-timeout 240
    printf 'Admin: http://admin.localhost:%s/admin\n' "${LAZ_DEV_HTTP_PORT:-18088}"
    printf 'First login: bash deploy/dev/dev.sh --project %s credentials\n' "$project"
    if [[ "$command" == demo ]]; then bash "$root/deploy/dev/seed-telemetry.sh" --project "$project" "$@"; fi;;
  seed) exec bash "$root/deploy/dev/seed-telemetry.sh" --project "$project" "$@";;
  targets) "${compose[@]}" --profile targets up -d --build --wait --wait-timeout 240
    printf 'Use SSH hosts target-a / target-b, port 22 inside the installation wizard.\n';;
  status) "${compose[@]}" ps -a;;
  test-awg) exec bash "$root/deploy/dev/smoke-awg31.sh" "$project-amnezia";;
  test-masque)
    command -v go >/dev/null || { echo 'Install the Go version from go.mod first.' >&2; exit 1; }
    fixture=(docker compose -p "$project-masque-install" -f "$root/deploy/dev/masque/compose.yml")
    if docker container inspect laz-masque-test-target >/dev/null 2>&1; then
      echo 'The MASQUE installation fixture already exists. Stop it before starting this isolated check.' >&2; exit 1
    fi
    trap '"${fixture[@]}" down -v' EXIT
    "${fixture[@]}" up -d --build
    cd "$root"
    MASQUE_INSTALL_CONTAINER=laz-masque-test-target go test ./internal/server/agent/masque -run '^TestInstallDocker$' -count=1 -timeout 15m;;
  credentials)
    echo 'Private local credentials. Do not share this output.'
    "${compose[@]}" exec -T server sh -c 'test ! -f /app/data/bootstrap-invite.json || cat /app/data/bootstrap-invite.json'
    for node in hysteria amnezia masque; do
      printf '\n%s SSH root password: ' "$node"
      "${compose[@]}" exec -T "$node" cat /lab/root-password
    done
    for node in target-a target-b; do
      if [[ -n $("${compose[@]}" ps -q "$node") ]]; then
        printf '\n%s SSH root password: ' "$node"
        "${compose[@]}" exec -T "$node" cat /credentials/root-password
      fi
    done
    printf '\n';;
  logs) exec "${compose[@]}" logs -f --tail 100 "${1:-server}";;
  stop) "${compose[@]}" --profile targets down;;
  reset)
    [[ ${1:-} == --yes ]] || { echo "Destructive: repeat with reset --yes to delete only $project data." >&2; exit 2; }
    "${compose[@]}" --profile targets down -v;;
  bench) command -v python3 >/dev/null || { echo 'Install Python 3: sudo apt install python3 (Ubuntu), brew install python (macOS).' >&2; exit 1; }
    exec python3 "$root/deploy/dev/loadtest/run.py" "$@";;
  *) help >&2; exit 2;;
esac
