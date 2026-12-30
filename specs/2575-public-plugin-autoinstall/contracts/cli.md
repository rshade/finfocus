# CLI contract

## Switch

| Source | Name | Notes |
| --- | --- | --- |
| Flag | `--auto-install` | Persistent on the root command. Bool. Wins when the user passed it. |
| Environment | `FINFOCUS_AUTO_INSTALL` | `1`, `true`, `0`, `false`. Anything else exits 2 on a command that consults it. |
| Config | `plugin_host.auto_install` | Boolean. Default false. Shown on the Config page. |

## Commands that install

- `finfocus cost projected` (not the unchanged-plan return)
- `finfocus cost actual`
- `finfocus cost estimate` (plan, single resource, and interactive)
- `finfocus overview`, including the text interface
- `finfocus --web` (the overview session)

## Commands that do not install

- `finfocus analyzer`
- `finfocus cost anomalies`, `finfocus cost compare`, and `finfocus cost push`.
  They reuse the overview pipeline and do not opt in, so a bad
  `FINFOCUS_AUTO_INSTALL` does not change their exit status.
- Any command whose only plugin use is `openPlugins` and is not in the list
  above
- `finfocus setup` (keeps its fixed list)

Bare `finfocus` inside a project delegates to overview. The root flag is
copied onto that command, including an explicit false. A bad
`FINFOCUS_AUTO_INSTALL` exits 2 before the text interface starts and before
`finfocus --web` listens.

`cost projected` installs for the resources `--filter` keeps. It also
installs the provider of a target that a kept resource references, on the
current side or the before side, when the filter removed that target.
Reference resolution type-resolves that target with the opened plugins. A
provider the filter removed, and that no kept resource references on either
side, is not installed.

## Error stream

Success, one line per provider, after a single download of that plugin:

```text
Installed aws-public vX.Y.Z for provider aws
```

Failure:

```text
Could not install aws-public for provider aws: <reason>
```

Ambiguous, names sorted:

```text
More than one public pricing plugin can price provider aws (aws-public, other-public). Run "finfocus plugin install" to choose one.
```

Could not read coverage or the embedded catalog:

```text
Could not check installed plugins, so no public pricing plugin was installed: <reason>
```

These lines are printed for text, JSON, and NDJSON. Standard output is
unchanged. A download failure does not change the command exit status.

## Installer options the tests assert

- `CatalogOnly: true`
- `RequireChecksumFile: true`
- `AcceptMissingChecksum: false`
- `SkipChecksum: false`
- `FallbackToLatest: true`
- Progress callback nil
