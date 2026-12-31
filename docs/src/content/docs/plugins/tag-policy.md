---
title: "Tag Policy Plugin"
description: "Report planned resources that are missing the tags your team requires."
layout: "docs"
---

## Overview

The tag-policy plugin is a policy source. It checks planned resources for
required tag keys and, when a rule lists them, allowed values. Results show up
in `finfocus policy check`, weighted by each resource's projected monthly cost,
and in `finfocus cost projected`. The dashboard API runs that same check.

FinFocus doesn't choose the tags. The
[FinOps Foundation](https://www.finops.org/wg/cloud-cost-allocation/) uses Cost
Center, Environment, Owner, and `Application` (or Project) as recurring examples.
The starter below is a file to copy. It's not installed, and it's not a
default.

## Install

```bash
make install-tag-policy
```

After the plugin's first release, `finfocus plugin install tag-policy` installs
it from the catalog. Set `policy_file` to your HuJSON file:

```hujson
{
  "plugins": {
    "tag-policy": {
      "policy_file": "required-tags.hujson"
    }
  }
}
```

The same setting is `FINFOCUS_PLUGIN_TAG_POLICY_POLICY_FILE`. Leave it unset
and the plugin doesn't load rules, so both commands report none. A missing
or invalid file stops the plugin at startup. The error includes the file and,
for a schema problem, the field.

## Starter file

```jsonc
{
  "rules": [
    {
      "id": "require-costcenter",
      "key": "CostCenter",
      "severity": "mandatory",
      "types": ["aws:*", "azure-native:*"]
    },
    {
      "id": "require-environment",
      "key": "Environment",
      "severity": "advisory",
      "allowed": ["dev", "staging", "prod"],
      "types": ["aws:*"]
    },
    {
      "id": "require-owner",
      "key": "Owner",
      "severity": "advisory",
      "types": ["aws:*", "azure-native:*"]
    },
    {
      "id": "require-application",
      "key": "Application",
      "severity": "advisory",
      "types": ["aws:*", "azure-native:*"]
    }
  ]
}
```

A rule applies only to the `types` it lists. Each entry is a glob on the
Pulumi type token. `*` matches any characters, including `/` and `:`, so
`aws:*` matches `aws:ec2/instance:Instance`. Any other resource isn't
applicable. Keys and allowed values match exactly, including case. A near miss
such as `costcenter` fails, and the error includes the key that was found.

## Where tags are read

| Cloud | Attribute |
| --- | --- |
| AWS (`aws`, `aws-native`) | `tags` laid over `tagsAll`. Each field may be an object or a list of `{key, value}` objects, including an empty list. A key present only through the provider's default tags passes, and the resource's own tags win when both set the same key. Any other value is an error result. |
| Azure (`azure`, `azure-native`, `azurerm`) | `tags` |
| GCP (`gcp`, `google`, `google-native`) | `labels`. GCP requires lowercase keys, so the mixed-case starter doesn't list `gcp:*`. |
| Kubernetes | `metadata.labels` |

A matching type with no tag field in that table is an error result. The plugin
doesn't guess.

When attributes are omitted because they exceed the size limit, a matching
rule returns an error result. That resource isn't counted as a pass or a
failure. The host removes credential-named property names before the plugin
receives them, so a map key such as `SecretTier` can never pass. A
`{key, value}` list stores that name in a string, and the host doesn't
remove it.

The [plugin README](https://github.com/rshade/finfocus/tree/main/plugins/tag-policy)
walks through the code as the example for writing a policy source.
