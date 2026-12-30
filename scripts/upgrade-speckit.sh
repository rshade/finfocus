#!/usr/bin/env bash
# Regenerate the Spec Kit files for every installed agent with the specify-cli
# pinned in mise.toml. It never passes --force: a hand-edited managed file stops
# the upgrade, because project rules belong in .specify/memory/constitution.md.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

specify="$(mise which specify)"
default="$(jq -r '.default_integration' .specify/integration.json)"
mapfile -t others < <(jq -r '.default_integration as $d | .installed_integrations[] | select(. != $d)' .specify/integration.json)

for key in "$default" "${others[@]}"; do
  "$specify" integration upgrade "$key" </dev/null
done

modified="$(python3 - <<'PY'
import hashlib, json, pathlib
for manifest in sorted(pathlib.Path(".specify/integrations").glob("*.json")):
    for name, digest in json.loads(manifest.read_text())["files"].items():
        path = pathlib.Path(name)
        if not path.exists() or hashlib.sha256(path.read_bytes()).hexdigest() != digest:
            print(name)
PY
)"
if [[ -n "$modified" ]]; then
  printf 'ERROR: these Spec Kit files are edited or missing, so the upgrade skipped them:\n%s\n' "$modified" >&2
  exit 1
fi
