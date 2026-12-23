#!/usr/bin/env bash
# Joins the tailnet, checks out a Pulumi repo and serves finfocus --web on a
# Tailscale Service. finfocus loads costs once, so it is relaunched on a timer
# and when the repo or a stack changes. A failed refresh keeps the old one up.
set -euo pipefail

: "${REPO_URL:?git URL of the Pulumi project}"
: "${ALLOWED_USERS:?comma-separated tailnet logins}"
TS_SERVICE=${TS_SERVICE:-finfocus}
REPO_REF=${REPO_REF:-main}
PROJECT_DIR=${PROJECT_DIR:-.}
REFRESH_SECONDS=${REFRESH_SECONDS:-86400}
POLL_SECONDS=${POLL_SECONDS:-300}
PORT=8765
SRC=/work/src
NEXT_SRC=/work/next
LOAD_TRIES=900

log() { printf '%s dash: %s\n' "$(date -u +%FT%TZ)" "$*" >&2; }

[ -n "${PULUMI_STATE_FILE:-}" ] || : "${PULUMI_ACCESS_TOKEN:?set it, or PULUMI_STATE_FILE}"

TS_STATE_DIR=${TS_STATE_DIR:-/data/tailscale}
[ -s "$TS_STATE_DIR/tailscaled.state" ] \
  || : "${TS_AUTHKEY:?tagged auth key for the first run; only tagged nodes can host a Service}"
mkdir -p "$TS_STATE_DIR" /data/pulumi-plugins /data/history
# In Kubernetes, containerboot would otherwise keep its state in a Secret.
export TS_KUBE_SECRET=''
export TS_SOCKET=/tmp/tailscaled.sock
TS_USERSPACE=true TS_AUTH_ONCE=true TS_STATE_DIR=$TS_STATE_DIR \
  TS_HOSTNAME=${TS_HOSTNAME:-finfocus-dash} containerboot &
boot=$!
unset TS_AUTHKEY
ts() { tailscale --socket="$TS_SOCKET" "$@"; }

dash=
stop() {
  trap - INT TERM
  log "stopping"
  ts serve drain "svc:$TS_SERVICE" 2>/dev/null || true
  [ -z "$dash" ] || { kill "$dash" 2>/dev/null; wait "$dash" 2>/dev/null; } || true
  kill "$boot" 2>/dev/null || true
  wait "$boot" 2>/dev/null || true
  exit "${1:-0}"
}
trap stop INT TERM

for _ in $(seq 60); do
  state=$(ts status --json 2>/dev/null | jq -r .BackendState) || state=
  [ "$state" = Running ] && break
  kill -0 "$boot" 2>/dev/null || { log "containerboot exited"; exit 1; }
  sleep 1
done
[ "$state" = Running ] || { log "tailscaled did not reach Running"; stop 1; }

HOST=$TS_SERVICE.$(ts status --json | jq -r .MagicDNSSuffix)
# Without a tunnel device, tailscaled hands connections to the node's own address
# to 127.0.0.1. On finfocus's port, that would skip Serve, which is what stops a
# forged Tailscale-User-Login. Claim the port there and send it nowhere.
ts serve --bg --tcp="$PORT" tcp://127.0.0.1:1
ts serve --service="svc:$TS_SERVICE" --https=443 --bg "127.0.0.1:$PORT"

# REPO_URL can hold a password, and Git repeats the URL in its errors.
hide_password() { sed -E 's#://[^/@]*@#://#g'; }

# A fresh checkout beside the one in use, which a running preview may be reading.
fetch_repo() {
  rm -rf "$NEXT_SRC"
  git clone -q --depth 1 --branch "$REPO_REF" "$REPO_URL" "$NEXT_SRC" 2> >(hide_password >&2)
}

list_stacks() { (cd "$1/$PROJECT_DIR" && pulumi stack ls --json ${PULUMI_ORG:+--organization "$PULUMI_ORG"}); }

# What the dashboard depends on: a commit, and when each stack last changed.
# Fails while a deployment is running, so its result is picked up once.
fingerprint() { # commit, stack list
  local changes
  changes=$(jq -ec 'if any(.updateInProgress // false) then false else map([.name, .lastUpdate]) end' <<<"$2") \
    && printf '%s %s\n' "$1" "$changes"
}

# Gets everything a launch needs without touching the running dashboard.
next_stacks='' next_creds='{}' next_print=''
prepare() {
  local listing='[]'
  fetch_repo || { log "cannot fetch the repo"; return 1; }
  if [ -z "${PULUMI_STATE_FILE:-}" ]; then
    listing=$(list_stacks "$NEXT_SRC") || { log "cannot list the project's stacks"; return 1; }
    next_stacks=${STACK:-$(jq -r 'map(.name) | join(",")' <<<"$listing")}
    [ -n "$next_stacks" ] || { log "the project has no stacks"; return 1; }
    if [[ $next_stacks == */*,* || $next_stacks == *,*/* ]]; then
      log "cannot show stacks from another organization together: $next_stacks; set PULUMI_ORG or STACK"
      return 1
    fi
    # A name given as org/stack may be listed without its organization.
    if ! jq -e --arg want "$next_stacks" 'map(.name) as $names | $want | split(",")
      | all(gsub("^ +| +$"; "") | IN($names[]) or (split("/") | last | IN($names[])))' \
      <<<"$listing" >/dev/null; then
      log "not every stack in STACK exists: $next_stacks"
      return 1
    fi
  elif ! (cd "$NEXT_SRC/$PROJECT_DIR" && jq -e '.deployment | objects
    | .resources | type == "array" or . == null' <"$PULUMI_STATE_FILE" >/dev/null 2>&1); then
    log "not a readable Pulumi state export: $PULUMI_STATE_FILE"
    return 1
  fi
  # The commit just fetched, not the newest: a later one triggers a refresh.
  if ! next_print=$(fingerprint "$(git -C "$NEXT_SRC" rev-parse HEAD)" "$listing"); then
    # At startup there is nothing to keep serving, so launch and refresh later.
    [ -z "$dash" ] || { log "a deployment is running"; return 1; }
    next_print=''
  fi
  if [ -n "${ESC_ENV:-}" ]; then
    next_creds=$(pulumi env open "$ESC_ENV" --format json | jq -ce '.environmentVariables // {}') \
      || { log "cannot open $ESC_ENV"; return 1; }
  fi
}

# Exports the ESC variables as data, so that no value is run as shell code.
export_creds() {
  local pair
  while IFS= read -r -d '' pair; do export "${pair?}"; done < <(jq -j \
    'to_entries[] | select(.key | test("^[A-Za-z_][A-Za-z0-9_]*$")) | "\(.key)=\(.value)\u0000"' <<<"$next_creds")
}

# finfocus loads a stack when its tab is first opened. Start them all instead.
# With one stack there is no stack list, and it loads by itself.
warm_stacks() {
  local base=http://127.0.0.1:$PORT stack
  local headers=(-H "Host: $HOST" -H "Tailscale-User-Login: ${ALLOWED_USERS%%,*}"
    -H "Origin: https://$HOST" -H 'Content-Type: application/json')
  local tries
  curl -s -o /dev/null --retry 30 --retry-delay 1 --retry-connrefused "$base/" || return 0
  for stack in ${1//,/ }; do
    curl -fsS -o /dev/null -X POST "${headers[@]}" -d '{}' "$base/api/stacks/$stack/activate" \
      || { log "could not start stack $stack"; continue; }
    # One at a time: each can run a pulumi preview, which needs over 1 GB.
    tries=0
    until curl -fsS -m 10 "${headers[@]}" "$base/api/stacks" 2>/dev/null \
      | jq -e --arg name "$stack" 'all(.stacks[]; .name != $name or .state != "loading")' >/dev/null; do
      [ $((tries += 1)) -lt "$LOAD_TRIES" ] \
        || { log "$stack is still loading; open the other stacks' tabs to load them"; return 0; }
      sleep 1
    done
  done
}

launch() {
  local stacks=$next_stacks source_args user users user_args=()
  if [ -n "${PULUMI_STATE_FILE:-}" ]; then
    source_args=(--pulumi-state "$PULUMI_STATE_FILE")
  else
    source_args=(--stack "$stacks")
  fi
  IFS=, read -ra users <<<"$ALLOWED_USERS"
  for user in "${users[@]}"; do user_args+=(--allowed-user "$user"); done
  rm -rf "$SRC"
  mv "$NEXT_SRC" "$SRC"
  log "serving $(git -C "$SRC" rev-parse --short HEAD) stacks=${stacks:-state file} at https://$HOST/"
  (
    cd "$SRC/$PROJECT_DIR"
    export_creds
    [ -z "${DASH_AWS_REGION:-}" ] || export AWS_REGION=$DASH_AWS_REGION
    # The printed URL holds a session token; container logs are widely readable.
    exec finfocus --web --no-browser --port "$PORT" "${source_args[@]}" \
      --allowed-host "$HOST" --trusted-proxy "${user_args[@]}" \
      > >(sed -u 's/token=[0-9a-f]*/token=REDACTED/')
  ) &
  dash=$!
  next_creds='{}'
  served_print=$next_print
  next_refresh=$((SECONDS + REFRESH_SECONDS))
  warm=''
  if [[ $stacks == *,* ]]; then
    warm_stacks "$stacks" &
    warm=$!
  fi
}

# Prints why a refresh is due. Returns 1 if none is, and 2 if it cannot tell.
refresh_reason() {
  local commit listing='[]' now
  if [ "$SECONDS" -ge "$next_refresh" ]; then
    echo "scheduled"
    return
  fi
  commit=$(git ls-remote "$REPO_URL" "refs/heads/$REPO_REF" 2>/dev/null | cut -f1) && [ -n "$commit" ] || return 2
  [ -n "${PULUMI_STATE_FILE:-}" ] || listing=$(list_stacks "$SRC" 2>/dev/null) || return 2
  now=$(fingerprint "$commit" "$listing") || return 1
  if [ "$now" != "$served_print" ]; then
    echo "repo or stack changed"
  else
    return 1
  fi
}

if [ -n "${PULUMI_ORG:-}" ]; then pulumi org set-default "$PULUMI_ORG" || stop 1; fi
prepare || stop 1
launch
checks=ok
next_poll=$((SECONDS + POLL_SECONDS))
while :; do
  kill -0 "$boot" 2>/dev/null || { log "tailscale exited"; stop 1; }
  kill -0 "$dash" 2>/dev/null || { log "finfocus exited"; stop 1; }
  if [ "$SECONDS" -ge "$next_poll" ]; then
    rc=0
    reason=$(refresh_reason) || rc=$?
    if [ "$rc" = 2 ] && [ "$checks" = ok ]; then
      log "cannot check for changes; still serving the old costs"
      checks=failing
    elif [ "$rc" != 2 ]; then
      checks=ok
    fi
    if [ "$rc" = 0 ]; then
      log "refreshing: $reason"
      if prepare; then
        # shellcheck disable=SC2086 # warm is one process ID, or nothing
        kill "$dash" $warm 2>/dev/null || true
        # shellcheck disable=SC2086
        wait "$dash" $warm || true
        launch
      else
        log "not refreshed; still serving the old costs, next try in ${POLL_SECONDS}s"
      fi
    fi
    next_poll=$((SECONDS + POLL_SECONDS))
  fi
  sleep 1
done
