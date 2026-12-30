# Quickstart validation

Run from a checkout of `2575-public-plugin-autoinstall`. Do not point these
checks at the developer's real plugin directory.

## Unit checks

```bash
go test ./internal/registry/ -count=1 -run 'AutoInstall|SelectPublic'
go test ./internal/config/ -count=1 -run 'AutoInstall|KnownSettings'
go test ./internal/cli/ -count=1 -run 'AutoInstall|PublicInstall'
```

Selection tests pass a catalog and a coverage set. They do not touch the
network. Installer tests pass a fake install function and assert
`CatalogOnly`, `RequireChecksumFile`, and `SkipChecksum == false`.

## Switch off

```bash
FINFOCUS_HOME=$(mktemp -d) FINFOCUS_AUTO_INSTALL= \
  ./bin/finfocus cost projected --help
```

`--help` must list `--auto-install`. A pricing run with the variable unset
and no config key must not create a plugin directory.

## Switch on, no network in CI

The unit test installs `aws-public` for an AWS descriptor and prints
`Installed aws-public v1.2.3 for provider aws`. A second call with that
plugin already covered installs nothing. An Azure descriptor installs
`azure-public`. Two marked plugins for one provider install nothing.

## Docs

Getting started names `--auto-install`, `plugin_host.auto_install`, and
`FINFOCUS_AUTO_INSTALL`. The setup reference says setup keeps its fixed
list. `make docs-cli` regenerates the inherited-options blocks.

## Dashboard

Render Overview and Config against a populated stack. Do not start a real
plugin download during that render. Config shows `plugin_host.auto_install`
defaulting to off. Overview still loads.
