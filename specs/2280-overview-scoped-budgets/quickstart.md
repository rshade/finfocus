# Quickstart: Scoped Budgets in Overview

Checks the feature end to end with the real binary, no plugins, and no cloud
credentials.

## Setup

```bash
make build
WORK="$(mktemp -d)"
mkdir -p "$WORK/home" "$WORK/proj"
cp testdata/overview/state-mixed-changes.json "$WORK/proj/state.json"
cat > "$WORK/home/config.hujson" <<'EOF'
{
  "cost": {
    "budgets": {
      "global": {"amount": 500, "currency": "USD"},
      "providers": {"aws": {"amount": 300}, "azure": {"amount": 150}},
      "tags": [{"selector": "team:platform", "amount": 100}],
      "types": {"aws:ec2/instance:Instance": {"amount": 80}}
    }
  }
}
EOF
export FINFOCUS_HOME="$WORK/home" FINFOCUS_CACHE_ENABLED=false
cd "$WORK/proj"
```

## JSON: every scope, then a selection

```bash
"$OLDPWD/bin/finfocus" overview --pulumi-state state.json --output json --yes \
  | jq -c '[.budgets[] | {budgetID, scope, limit}]'
# 5 entries: global, provider:aws, provider:azure, tag:team:platform, type:...

"$OLDPWD/bin/finfocus" overview --pulumi-state state.json --output json --yes \
  --budget-scope provider=aws | jq -c '[.budgets[].scope]'
# ["provider:aws"]

"$OLDPWD/bin/finfocus" overview --pulumi-state state.json --output json --yes \
  | jq -r .budgetDisplay.footerDisplay
# Budget: OK $0.00 / $500.00 (0.0%)   (the global limit, not 1,130)
```

## Plain: the cost projected block

```bash
"$OLDPWD/bin/finfocus" overview --pulumi-state state.json --plain --yes \
  --budget-scope global,type
# Table, then BUDGET STATUS with GLOBAL and BY TYPE only.
```

## Exit code ignores the selection

Set the type budget to `0.01` with an alert at 100% and run with priced rows
(a plugin, or the e2e fixture plugin); `--exit-on-threshold` exits with the
budget code with and without `--budget-scope global`.

## Web

```bash
"$OLDPWD/bin/finfocus" --web --no-browser --port 18762 --pulumi-state state.json
```

Open the logged URL: the Overview "Budget health" panel lists the five scopes
and its first line reads `Budget: OK $0.00 / $500.00 (0.0%)`. Stop the server
by its PID.
