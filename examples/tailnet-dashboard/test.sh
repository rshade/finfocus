#!/usr/bin/env bash
# Runs start.sh in the built image with stand-ins for everything external.
set -euo pipefail
IMAGE=${1:-finfocus-dashboard}
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

run() { docker run --rm -i --network none --entrypoint bash \
  -v "$HERE/start.sh:/usr/local/bin/start.sh:ro" "$IMAGE" -s "$1" <<'INNER'
set -euo pipefail
B=/tmp/bin C=/tmp/ctl R=/tmp/repo; mkdir -p $B $C $R
stub() { cat >"$B/$1"; chmod +x "$B/$1"; }
stub containerboot <<<'#!/bin/bash
exec sleep 600'
stub tailscale <<<'#!/bin/bash
[[ $* != *" serve "* ]] || echo "$*" >>/tmp/ctl/served
[[ $* != *status* ]] || echo "{\"BackendState\":\"Running\",\"MagicDNSSuffix\":\"example.ts.net\"}"'
stub finfocus <<<'#!/bin/bash
echo "$$ $* cred=${CRED:-none}" >>/tmp/ctl/launches; cp /tmp/ctl/served /tmp/ctl/served-at-launch; exec sleep 600'
stub pulumi <<<'#!/bin/bash
[ ! -e /tmp/ctl/down ] || exit 1
echo "$*" >>/tmp/ctl/listed
if [[ $* == *"--organization acme"* ]]; then echo "[{\"name\":\"dev\"}]"; exit; fi
if [ "$1" = env ]; then jq -n --rawfile c /tmp/ctl/cred "{environmentVariables: {CRED: (\$c | rtrimstr(\"\\n\"))}}"; elif [ -e stacks.json ]; then cat stacks.json; else cat /tmp/ctl/stacks; fi'
stub curl <<<'#!/bin/bash
[[ $* != */activate* ]] || echo "$*" >>/tmp/ctl/activated
[[ $* != */api/stacks ]] || cat /tmp/ctl/loading 2>/dev/null || echo "{\"stacks\":[]}"'
# When they last changed, whether one is deploying, and their names (default dev).
stacks() {
  local at=$1 busy=$2; shift 2
  printf '%s\n' "${@:-dev}" | jq -Rn --arg at "$at" --argjson busy "$busy" \
    '[inputs | {name: ., lastUpdate: $at, updateInProgress: $busy}]' >$C/new
  mv $C/new $C/stacks
}
export PATH=$B:$PATH GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@e GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@e
git init -q -b main $R; git -C $R commit -q --allow-empty -m one
git -C $R branch a/main # also ends in "main", and sorts first
stacks t1 false; echo one >$C/cred; : >$C/launches

start() { # refresh seconds, then extra environment
  : >$C/launches; : >$C/activated; : >$C/served; rm -rf /work/src
  TS_AUTHKEY=x REPO_URL=file://$R ALLOWED_USERS=a@example.com PULUMI_ACCESS_TOKEN=x ESC_ENV=e \
    POLL_SECONDS=1 REFRESH_SECONDS=$1 env "${@:2}" bash /usr/local/bin/start.sh 2>$C/log & main=$!
}
count() { wc -l <$C/launches; }
alive() { kill -0 "$(tail -1 $C/launches | cut -d' ' -f1)" 2>/dev/null; }
fail() { echo "FAIL $*"; cat $C/log $C/launches; exit 1; }
want() { # launches, name: reached within 8s, then stable for 3s
  for _ in $(seq 40); do [ "$(count)" -ge "$1" ] && break; sleep 0.2; done
  sleep 3
  [ "$(count)" = "$1" ] && alive || fail "$2: $(count) launches, wanted $1"
  echo "ok   $2"
}

changes() {
start 600
want 1 "no change, no refresh"
head -1 $C/served-at-launch | grep -q -- '--tcp=8765 tcp://127.0.0.1:1' || fail "node port open when finfocus starts"
echo "ok   the port on the node address is closed first"
git -C $R commit -q --allow-empty -m two
want 2 "new commit refreshes once"
[ "$(git -C /work/src rev-parse HEAD)" = "$(git -C $R rev-parse HEAD)" ] || fail "old commit served"
stacks t1 true;  want 2 "running deployment waits"
stacks t2 false; want 3 "finished deployment refreshes once"
touch $C/down;   want 3 "Pulumi outage is not a change"
git -C $R commit -q --allow-empty -m three
want 3 "commit during an outage waits"
echo 'two $(touch /tmp/ctl/ran)' >$C/cred; rm $C/down
grep -q "cannot check for changes" $C/log || fail "outage not logged"
[ "$(grep -c "cannot check for changes" $C/log)" = 1 ] || fail "outage logged at every check"
want 4 "refresh catches up after the outage"
tail -1 $C/launches | grep -qF 'cred=two $(touch' && [ ! -e $C/ran ] || fail "credentials stale or run as code"
echo '[{"name":"moved","lastUpdate":"t9"}]' >$R/stacks.json
git -C $R add stacks.json; git -C $R commit -q -m four
want 5 "commit that changes the project refreshes once"
tail -1 $C/launches | grep -q -- '--stack moved' || fail "stacks read from the old commit"
kill $main; wait $main || true
}

failures() {
start 5; want 1 "second run starts"; touch $C/down; sleep 5
[ "$(count)" = 1 ] && alive && grep -q "not refreshed; still serving the old costs" $C/log || fail "failed refresh kept serving"
echo "ok   failed scheduled refresh keeps serving"
kill $main; wait $main || true

start 600; rc=0; wait $main || rc=$?
[ $rc = 1 ] && [ "$(count)" = 0 ] || fail "first launch without Pulumi: rc=$rc"
echo "ok   first launch without Pulumi exits 1"
rc=0; start 600 REPO_URL=https://user:hunter2@localhost/x; wait $main || rc=$?
[ $rc = 1 ] && ! grep -q hunter2 $C/log || fail "password in the log"
echo "ok   no repo password in the log"
}

busy() {
start 5; want 1 "third run starts"; stacks t1 true; sleep 5
[ "$(count)" = 1 ] && alive || fail "scheduled refresh ran during a deployment"
echo "ok   scheduled refresh waits for a running deployment"
stacks t2 false; for _ in $(seq 20); do [ "$(count)" -ge 2 ] && break; sleep 0.2; done
[ "$(count)" = 2 ] || fail "no refresh after the deployment"
echo "ok   and runs when it finishes"
}

fixed_stack() {
start 5 STACK=dev ESC_ENV=; want 1 "named stack starts"; touch $C/down; sleep 5
[ "$(count)" = 1 ] && alive || fail "named stack: an outage replaced the dashboard"
echo "ok   named stack survives an outage at the scheduled refresh"
kill $main; wait $main || true; rm $C/down
stacks t1 false dev prod
start 600 STACK=dev,prod; want 1 "named stacks start"
stacks t2 false dev other-org/prod; want 1 "a named stack that is gone keeps the old dashboard"
kill $main; wait $main || true

echo '{"deployment":{}}' >$R/state.json; git -C $R add state.json; git -C $R commit -q -m state
start 600 PULUMI_STATE_FILE=state.json; want 1 "state file starts"
echo '{"deployment":' >$R/state.json; git -C $R commit -q -a -m broken
want 1 "a broken state file keeps the old dashboard"
git -C $R rm -q state.json; git -C $R commit -q -m gone
want 1 "a missing state file keeps the old dashboard"
}

many_stacks() {
stacks t1 false dev prod
activated() { grep -c "Tailscale-User-Login: a@example.com.*/api/stacks/$1/activate" $C/activated || true; }
echo '{"stacks":[{"name":"dev","state":"loading"}]}' >$C/loading
start 600; want 1 "two stacks launch together"
grep -q -- '--stack dev,prod' $C/launches || fail "stack list"
[ "$(activated dev) $(activated prod)" = "1 0" ] || fail "second stack did not wait for the first"
echo "ok   stacks load one at a time"
: >$C/loading; sleep 2
[ "$(activated prod)" = 0 ] || fail "a failed status check started the next stack"
echo "ok   a failed status check does not start the next stack"
rm $C/loading; sleep 2
[ "$(activated dev) $(activated prod)" = "1 1" ] || fail "stacks not started"
stacks t2 false dev prod; want 2 "two stacks refresh"
[ "$(activated dev) $(activated prod)" = "2 2" ] || fail "stacks not started after a refresh"
echo "ok   every stack is started, again after a refresh"
stacks t3 false dev other-org/prod; want 2 "stacks from another organization are refused"
grep -q PULUMI_ORG $C/log || fail "no hint about PULUMI_ORG"
kill $main; wait $main || true
echo '{"stacks":[{"name":"dev","state":"loading"}]}' >$C/loading; stacks t4 false dev prod
start 600; want 1 "refresh during loading starts"
stacks t5 false dev; want 2 "refresh while a stack is loading"
rm $C/loading; sleep 2
[ "$(activated prod)" = 0 ] || fail "the old loader outlived the refresh"
echo "ok   the old loader stops at a refresh"
kill $main; wait $main || true
start 600 PULUMI_ORG=acme; want 1 "one organization starts"
grep -q -- '--organization acme' $C/listed || fail "stacks not limited to PULUMI_ORG"
}

# A commit that lands after the fetch, simulated by a git that pushes one.
race() {
real=$(command -v git)
stub git <<GIT
#!/bin/bash
$real "\$@"; rc=\$?
if [[ "\$*" == *"clone "* && ! -e $C/raced ]]; then
  touch $C/raced; $real -C $R commit -q --allow-empty -m raced
fi
exit \$rc
GIT
start 600; want 2 "commit during a launch is picked up"
[ "$(git -C /work/src rev-parse HEAD)" = "$(git -C $R rev-parse HEAD)" ] || fail "old commit served"
}
"$1"
INNER
}

pids=() rc=0
for scenario in changes failures busy fixed_stack many_stacks race; do
  run "$scenario" & pids+=($!)
done
for pid in "${pids[@]}"; do wait "$pid" || rc=1; done
exit $rc
