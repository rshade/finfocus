# Tag policy plugin

`tag-policy` is a small policy source. It checks planned resources for required
tag keys and, when you list them, allowed values. It is useful on its own, and
it is the example to copy when you write your own policy source.

FinFocus does not ship a required-tag list. The
[FinOps Foundation](https://www.finops.org/wg/cloud-cost-allocation/) uses Cost
Center, Environment, Owner, and Application (or Project) as recurring examples.
Copy the starter below and change it. Nothing in this plugin is a default.

## Install

From a checkout of this repository:

```bash
make install-tag-policy
```

`finfocus plugin install tag-policy` works after the plugin's first release.

Point the `policy_file` setting at your file. The environment variable is
`FINFOCUS_PLUGIN_TAG_POLICY_POLICY_FILE`.

```hujson
{
  "plugins": {
    "tag-policy": {
      "policy_file": "required-tags.hujson"
    }
  }
}
```

With no `policy_file`, the plugin loads no rules. Cost commands are unchanged.
A file that is missing or invalid stops the plugin at startup. The log names
the file and, for a schema problem, the field.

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

Run `finfocus policy check` from the project. Each failure is weighted by the
resource's projected monthly cost. The same results are on the dashboard Policy
page, which calls the same check.

## What a rule does

A rule applies only to the `types` it lists. Each entry is a glob on the Pulumi
type token. `*` matches any characters, including `/` and `:`, so `aws:*`
matches `aws:ec2/instance:Instance`. `?` matches one character. A resource
outside those globs is not applicable. The plugin does not guess which types
are taggable.

Keys and allowed values match exactly, including case. `costcenter` does not
satisfy `CostCenter`, and the failure names the key that was found.

Tags are read from `ResourceDescriptor.attributes`:

| Cloud | Attribute |
| --- | --- |
| AWS (`aws`, `aws-native`) | `tags` laid over `tagsAll`. An object or a `{key, value}` list both count. Any other shape is an error. |
| Azure (`azure`, `azure-native`, `azurerm`) | `tags` |
| GCP (`gcp`, `google`, `google-native`) | `labels`. Keys must be lowercase, so the starter does not list `gcp:*`. |
| Kubernetes | `metadata.labels` |

A type outside that set, when a rule matches it, is an error result. The
plugin does not invent a tag field.

A resource whose attributes were not sent (the host omits them when they
exceed the size limit) is an error result for any rule that applies. It is
not a pass and not a failure. An empty attribute object is sent, so a missing
key fails.

## Writing your own policy source

The plugin is one module, `plugins/tag-policy`, and it does not import
FinFocus core. Four pieces are the whole service.

`plugin.go` `Info` advertises only `PLUGIN_CAPABILITY_POLICY_SOURCE`, plus the
`policy_file` setting. `WithCapabilities` replaces interface discovery, so the
embedded `BasePlugin` cost methods are not advertised and cost commands never
call this process for a price.

`cmd/main.go` reads the setting before `pluginsdk.Serve`. A blank value is no
rules. `Load` (`policy.go`) parses HuJSON, rejects unknown fields, and returns
an error that names the file and the field. `run` logs that error and exits 1,
which stops startup.

`EvaluatePolicies` calls `pluginsdk.ValidateEvaluatePoliciesRequest` first and
returns one result per resource, in order. `Policy.evaluate` emits one outcome
per rule. A glob miss is `NOT_APPLICABLE`. A matching rule that cannot be read
replaces the whole result with an error, because a pass is only for a resource
the plugin actually checked.

`resourceTags` is the cloud-specific read. `awsTags` copies `tagsAll` and then
writes `tags` on top. Extend that function, or replace `evaluate`, when your
rules are not tags. Keep the request validation, the one-result-per-resource
order, and the rule that a resource you could not evaluate is never a pass.

The host removes credential-named property names and secret values before a
plugin sees attributes. A map key whose name contains `secret`, `token`,
`password`, `credential`, `privatekey`, `accesskey`, or `connectionstring`
(for example `SecretTier`) can never pass. A `{key, value}` list stores that
name in a string, which the host does not remove. Rename a map key in your
tagging standard, or check it somewhere that is allowed to see the value.
