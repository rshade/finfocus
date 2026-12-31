---
title: Analyzer Setup
description: Setting up FinFocus as a Pulumi Analyzer Policy Pack
---

FinFocus integrates with Pulumi's analyzer framework as a **Policy Pack**. This allows you to see real-time cost
estimates directly within your `pulumi preview` and `pulumi up` workflow.

## Prerequisites

- [Pulumi CLI](https://www.pulumi.com/docs/get-started/install/) installed
- `finfocus` binary built (run `make build`)

## Setup Instructions

`finfocus analyzer install` creates the policy pack at `~/.finfocus/analyzer`.
The directory holds:

- `PulumiPolicy.yaml`
- `pulumi-analyzer-policy-finfocus`, which Pulumi before 3.270.0 starts
- `pulumi-language-finfocus`, which Pulumi 3.270.0 and later starts

On Windows both entries end in `.exe`.

If `FINFOCUS_HOME` is set, the pack is in `$FINFOCUS_HOME/analyzer` instead. Use
that path in the commands on this page.

```bash
finfocus analyzer install
```

An existing pack that has only `pulumi-analyzer-policy-finfocus` is updated by
running `finfocus analyzer install` again.

### Enable the Analyzer

The pack directory must be on your PATH, and the preview must point at that
directory. Pulumi 3.270.0 and later starts `pulumi-language-finfocus` from
PATH. Older releases start `pulumi-analyzer-policy-finfocus` the same way.

Pass the pack with the `--policy-pack` flag, locally and in CI/CD:

```bash
export PATH="${HOME}/.finfocus/analyzer:${PATH}"
pulumi preview --policy-pack ~/.finfocus/analyzer
```

Where you can't change the command, such as in Pulumi Deployments, set
`PULUMI_OPTION_POLICY_PACK` instead. It needs Pulumi 3.208.0 or later. Older
releases ignore it, and the costs don't appear. The pack directory must still be on your
PATH:

```bash
export PATH="${HOME}/.finfocus/analyzer:${PATH}"
export PULUMI_OPTION_POLICY_PACK="${HOME}/.finfocus/analyzer"
pulumi preview
```

## Usage

Once configured, cost estimates will appear as **advisory diagnostics** in your Pulumi output:

```text
Policies:
    finfocus@v0.3.0 (local: ~/.finfocus/analyzer)
        - [advisory] [severity: low]  cost-estimate  (aws:ec2/instance:Instance: my-instance)
          Estimated Monthly Cost: $7.50 USD (source: aws-public)
        - [advisory] [severity: low]  stack-cost-summary  (pulumi:pulumi:Stack: my-stack)
          Total Estimated Monthly Cost: $7.50 USD (1 resources analyzed)
```

A resource the plugin prices as spot adds its spot label after the cost line,
for example `Estimated Monthly Cost: $21.90 USD (source: aws-public) |
SPOT · risk 0.12 · -62% vs on-demand`.

## Troubleshooting

### no language plugin '`pulumi-language-finfocus`'

Pulumi 3.270.0 and later fails the preview when the language plugin entry is
missing:

```text
no language plugin 'pulumi-language-finfocus' found in the workspace or on your $PATH
```

Pulumi may also print a 404 while looking up a download named `pulumi-finfocus`
(`could not find latest version`). Re-run `finfocus analyzer install` and keep
`~/.finfocus/analyzer` on `PATH`.

### `could not start policy pack`

Ensure:

1. `~/.finfocus/analyzer/` contains `PulumiPolicy.yaml`,
   `pulumi-analyzer-policy-finfocus`, and `pulumi-language-finfocus`
   (both binaries end in `.exe` on Windows).
2. The directory is on your PATH: `export PATH="${HOME}/.finfocus/analyzer:${PATH}"`.
   Pulumi searches PATH for the entry it starts. Placing the files only in the
   policy pack directory isn't sufficient.

### No cost diagnostics appear

1. Verify that `PulumiPolicy.yaml` exists in the same directory as the binary.
2. Ensure you are passing the correct path to `--policy-pack`. If you set
   `PULUMI_OPTION_POLICY_PACK` instead, check that Pulumi is 3.208.0 or later.
3. Check logs by enabling debug mode:

   ```bash
   FINFOCUS_LOG_LEVEL=debug pulumi preview --policy-pack ~/.finfocus/analyzer
   ```

### The total is $0.00

The analyzer runs but doesn't find the plugins. This happens when `PULUMI_HOME` differs
between the step that installs plugins and the step that runs the preview, as it
can in Pulumi Deployments. FinFocus looks for plugins in
`$PULUMI_HOME/finfocus/plugins` when `PULUMI_HOME` is set, and in
`~/.finfocus/plugins` when it isn't.

Set `FINFOCUS_HOME` to the same value for both steps. It takes precedence over
`PULUMI_HOME`:

```bash
export FINFOCUS_HOME="${HOME}/.finfocus"
```

`FINFOCUS_PLUGIN_DIR`, then the `plugin_dir` config key, override that plugin
directory. If you use either one, it must also match in both steps.

## Technical Details

For a deep dive into how the analyzer works, see the [Analyzer Integration Guide](../analyzer-integration.md).
